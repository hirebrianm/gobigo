package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The two bounds this proof states, written the way describeBound renders them. The
// symbol is N unless the parameter owns that name, so the last row is the one whose
// bound names something else.
const (
	traversalBound = "Θ(1 + N)/established"
	occupiedBound  = "Θ(1 + M)/established"

	// The substrings each form's storage evidence names for its reused locals.
	integerReuse     = "reuses that same fixed-width int accumulator in place"
	integerPairReuse = "reuses those same two fixed-width int locals in place"
)

// integerTraversalFile holds one fixture per supported and refused shape of the whole
// declaration, each on one line so the shape it pins is readable at a glance. The
// block after Conditioned spells the same one step four ways over each admitted loop
// shape; the refusals name a wrong stride, a wrong destination, a wrong source and a
// prelude that is neither `c := 0` nor a bare `var c int`. The countdown block holds
// the descending form's supported shapes and refusals, each named so its anchor stays
// unique in this file.
const integerTraversalFile = `package demo

type Rank int

type MyInt int

const Max = 4

func Counted(n int) int { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func CountedAdd(n int) int { c := 0; for i := 0; i < n; i++ { c += i }; return c }
func Ranged(n int) int { c := 0; for range n { c++ }; return c }
func RangedSum(n int) int { c := 0; for i := range n { c += i }; return c }
func Conditioned(n int) int { i := 0; for i < n { i++ }; return i }

func CountedPlusOne(n int) int { c := 0; for i := 0; i < n; i++ { c += 1 }; return c }
func CountedSum(n int) int { c := 0; for i := 0; i < n; i++ { c = c + 1 }; return c }
func CountedReverse(n int) int { c := 0; for i := 0; i < n; i++ { c = 1 + c }; return c }
func RangedPlusOne(n int) int { c := 0; for range n { c += 1 }; return c }
func RangedReverse(n int) int { c := 0; for range n { c = 1 + c }; return c }
func ConditionedPlusOne(n int) int { c := 0; for c < n { c += 1 }; return c }
func ConditionedReverse(n int) int { c := 0; for c < n { c = 1 + c }; return c }

func Renamed(count int) int { sum := 0; for step := 0; step < count; step++ { sum += step }; return sum }
func OwnsN(N int) int { c := 0; for i := 0; i < N; i++ { c++ }; return c }
func ConditionedN(N int) int { i := 0; for i < N { i++ }; return i }

func CountedGreater(n int) int { c := 0; for i := 0; n > i; i++ { c++ }; return c }
func ConditionedGreater(n int) int { i := 0; for n > i { i++ }; return i }

// The countdown form: a fresh index short-declared from the parameter itself, one of
// the four guards positiveGuard admits over that very index, and that index's own
// one-step decrement, i--, i -= 1 or i = i - 1. The refusals name a wrong read or a
// different start, a guard that admits zero, a post that is not that index's own
// decrement — a reversed subtraction, a stride other than one or a statement writing
// the parameter — and a body that writes the index or the parameter or steps by two.
func Countdown(n int) int { c := 0; for i := n; i > 0; i-- { c++ }; return c }
func AboveZero(n int) int { c := 0; for i := n; 0 < i; i-- { c++ }; return c }
func AtLeastOne(n int) int { c := 0; for i := n; i >= 1; i-- { c++ }; return c }
func OneAtLeast(n int) int { c := 0; for i := n; 1 <= i; i-- { c++ }; return c }
func CountdownPlusOne(n int) int { c := 0; for i := n; i > 0; i-- { c += 1 }; return c }
func CountdownSum(n int) int { c := 0; for i := n; i > 0; i-- { c = c + 1 }; return c }
func CountdownReversed(n int) int { c := 0; for i := n; i > 0; i-- { c = 1 + c }; return c }
func CountdownIndexSum(n int) int { sum := 0; for k := n; 0 < k; k-- { sum += k }; return sum }
func Descending(count int) int { total := 0; for step := count; step > 0; step-- { total += step }; return total }
func CountdownOwnsN(N int) int { c := 0; for i := N; i > 0; i-- { c++ }; return c }

// The same three shapes with the accumulator declared bare, "var total int", instead of
// short-declared from zero. Renamed names keep each loop's text unique in this file.
func VarCounted(count int) int { var total int; for step := 0; step < count; step++ { total++ }; return total }
func VarConditioned(limit int) int { var passes int; for passes < limit { passes++ }; return passes }
func VarCountdown(count int) int { var digits int; for step := count; step > 0; step-- { digits++ }; return digits }

// LiteralStart is the fixed-count rule's descending shape rather than this
// traversal's, whose countdown must start at the parameter itself; Literal below is
// its ascending counterpart. TestIntegerTraversalFileFixedCountFunctions covers both.
func LiteralStart(n int) int { c := 0; for i := Max; i > 0; i-- { c++ }; return c }
func AlienStart(n int) int { c := 0; for i := other; i > 0; i-- { c++ }; return c }
func ShiftedStart(n int) int { c := 0; for i := n + 1; i > 0; i-- { c++ }; return c }
func NonpositiveGuard(n int) int { c := 0; for i := n; i >= 0; i-- { c++ }; return c }
func TwoGuard(n int) int { c := 0; for i := n; i > 1; i-- { c++ }; return c }
func AlienGuard(n int) int { c := 0; for i := n; other > 0; i-- { c++ }; return c }
func NoPost(n int) int { c := 0; for i := n; i > 0; { c++ }; return c }
func AssignPost(n int) int { c := 0; for i := n; i > 0; i -= 1 { c++ }; return c }
func SpelledPost(n int) int { c := 0; for i := n; i > 0; i = i - 1 { c++ }; return c }
func PostReversed(n int) int { c := 0; for i := n; i > 0; i = 1 - i { c++ }; return c }
func PostReadsParameter(n int) int { c := 0; for i := n; i > 0; i = n - 1 { c++ }; return c }
func PostWritesParameter(n int) int { c := 0; for i := n; i > 0; n = i - 1 { c++ }; return c }
func PostAssignStride(n int) int { c := 0; for i := n; i > 0; i -= 2 { c++ }; return c }
func PostSpelledStride(n int) int { c := 0; for i := n; i > 0; i = i - 2 { c++ }; return c }
func AscendingPost(n int) int { c := 0; for i := n; i > 0; i++ { c++ }; return c }
func AlienPost(n int) int { c := 0; for i := n; i > 0; c-- { c++ }; return c }
func CountdownWritesIndex(n int) int { c := 0; for i := n; i > 0; i-- { i--; c++ }; return c }
func CountdownWritesParameter(n int) int { c := 0; for i := n; i > 0; i-- { n-- }; return c }
func CountdownBadStride(n int) int { c := 0; for i := n; i > 0; i-- { c += 2 }; return c }
func CountdownBadSumStride(n int) int { c := 0; for i := n; i > 0; i-- { c = c + 2 }; return c }
func CountdownTwoStatements(n int) int { c := 0; for i := n; i > 0; i-- { c++; c++ }; return c }
func WrongLoop(n int, m int) int { c := 0; for i := m; i > 0; i-- { c++ }; return c }

func Second(n int, m int) int { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func Grouped(n, m int) int { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func Variadic(n ...int) int { c := 0; for i := 0; i < len(n); i++ { c++ }; return c }
func NamedType(n MyInt) int { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func NamedResult(n int) (value int) { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func (r Rank) Method(n int) int { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func Generic[N ~int](n N) N { var c N; for i := N(0); i < n; i++ { c++ }; return c }

func TwoStatements(n int) int { c := 0; for i := 0; i < n; i++ { c += i; c++ }; return c }
func AddsParameter(n int) int { c := 0; for i := 0; i < n; i++ { c += n }; return c }
func ShiftedAdd(n int) int { c := 0; for i := 0; i < n; i++ { c += i + 1 }; return c }
func ConvertedAdd(n int) int { c := 0; for i := 0; i < n; i++ { c += int(i) }; return c }
func WritesIndex(n int) int { c := 0; for i := range n { i++; c++ }; return c }
func WritesParameter(n int) int { c := 0; for i := 0; i < n; i++ { n++; c++ }; return c }
func Started(n int) int { c := 0; for i := 1; i < n; i++ { c++ }; return c }
func Elsewhere(n int) int { c := 0; for i := 0; i < n; i++ { c++ }; return n }

func Wrapped(n int) int { c := 0; if n > 0 { for i := 0; i < n; i++ { c++ } }; return c }
func Shadowed(n int) int { limit := n; c := 0; for i := 0; i < limit; i++ { c++ }; return c }
func Broken(n int) int { c := 0; for i := 0; i < n; i++ { c++ }; return c + missing }
var other int
func Mutate(n int) int { c := 0; for i := 0; i < n; i++ { n++ }; return c }
func Shift(n int) int { c := 0; for i := 0; i < n; i++ { c += other }; return c }
func Unrelated(n int) int { c := 0; for range other { c++ }; return c }
func WrongLimit(n int) int { c := 0; for i := 0; i < other; i++ { c++ }; return c }
func Assigned(n int) int { c := 0; for other = range n { c += other }; return c }
func BadStride(n int) int { c := 0; for range n { c += 2 }; return c }
func BadSumStride(n int) int { c := 0; for i := 0; i < n; i++ { c = c + 2 }; return c }
func BadDestination(n int) int { c := 0; for range n { other = c + 1 }; return c }
func BadSource(n int) int { c := 0; for range n { c = other + 1 }; return c }
func VarInitialized(limit int) int { var passes int = 0; for pass := 0; pass < limit; pass++ { passes++ }; return passes }
func VarGrouped(count int) int { var total, spare int; for step := 0; step < count; step++ { total++; spare++ }; return total + spare }
func VarForeign(count int) int { var total int; for step := 0; step < count; step++ { other += step }; return total }
func VarNonInt(limit int) int { var tally MyInt; for index := 0; index < limit; index++ { tally++ }; return int(tally) }
func VarPackage(count int) int { for step := 0; step < count; step++ { other++ }; return other }
func Rebound(n int) int { c := 0; for n := 0; n < n; n++ { c++ }; return c }
func Literal(n int) int { c := 0; for i := 0; i < Max; i++ { c++ }; return c }
func Escapes(n int) int { c := 0; take := &c; for range n { *take += 1 }; return c }

func ConditionedNoCondition(n int) int { c := 0; for { c++ }; return c }
func ConditionedWithInit(n int) int { c := 0; for i := 0; i < n; { c++ }; return c }
func InitReset(n int) int { c := 0; for c = -n; c < n; { c++ }; return c }
func Inclusive(n int) int { c := 0; for c <= n { c++ }; return c }
func OtherLeft(n int) int { c := 0; for other < n { c++ }; return c }
func OtherRight(n int) int { c := 0; for c < other { c++ }; return c }
func ConditionedWithPost(n int) int { c := 0; for ; c < n; c++ { c++ }; return c }
func ConditionedTwoStatements(n int) int { c := 0; for c < n { c++; c++ }; return c }
func ConditionedInclusiveSum(n int) int { c := 0; for c <= n { c = 1 + c }; return c }
func ConditionedDecrement(n int) int { c := 0; for c < n { c-- }; return c }
func ConditionedOther(n int) int { c := 0; for c < n { other++ }; return c }
func ConditionedReversed(n int) int { c := 0; for n < c { c++ }; return c }
func CountedCeiled(n int) int { c := 0; for i := 0; n >= i; i++ { c++ }; return c }
func CountedSwapped(n int) int { c := 0; for i := 0; i > n; i++ { c++ }; return c }
func ConditionedCeiled(n int) int { i := 0; for n >= i { i++ }; return i }
func ConditionedSwapped(n int) int { i := 0; for i > n { i++ }; return i }
func ConditionedAlien(n int) int { c := 0; for other > c { c++ }; return c }
`

func TestIntegerTraversalIsLinearInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, integerTraversalFile)
	for _, expectation := range []struct {
		declaration string
		loop        string
		bound       string
		definition  string
	}{
		{"func Counted", "for i := 0; i < n; i++ { c++ }", traversalBound, "N = max(0, n)"},
		{"func CountedAdd", "for i := 0; i < n; i++ { c += i }", traversalBound, "N = max(0, n)"},
		{"func Ranged", "for range n { c++ }", traversalBound, "N = max(0, n)"},
		{"func RangedSum", "for i := range n { c += i }", traversalBound, "N = max(0, n)"},
		{"func Conditioned", "for i < n { i++ }", traversalBound, "N = max(0, n)"},
		{"func Renamed", "for step := 0; step < count; step++ { sum += step }", traversalBound,
			"N = max(0, count)"},
		{"func OwnsN", "for i := 0; i < N; i++ { c++ }", occupiedBound, "M = max(0, N)"},
		{"func ConditionedN", "for i < N { i++ }", occupiedBound, "M = max(0, N)"},
		{"func CountedGreater", "for i := 0; n > i; i++ { c++ }", traversalBound, "N = max(0, n)"},
		{"func ConditionedGreater", "for n > i { i++ }", traversalBound, "N = max(0, n)"},
		// The one step in its other spellings, over each of the three loop shapes
		// the rule admits.
		{"func CountedPlusOne", "for i := 0; i < n; i++ { c += 1 }", traversalBound, "N = max(0, n)"},
		{"func CountedSum", "for i := 0; i < n; i++ { c = c + 1 }", traversalBound, "N = max(0, n)"},
		{"func CountedReverse", "for i := 0; i < n; i++ { c = 1 + c }", traversalBound, "N = max(0, n)"},
		{"func RangedPlusOne", "for range n { c += 1 }", traversalBound, "N = max(0, n)"},
		{"func RangedReverse", "for range n { c = 1 + c }", traversalBound, "N = max(0, n)"},
		{"func ConditionedPlusOne", "for c < n { c += 1 }", traversalBound, "N = max(0, n)"},
		{"func ConditionedReverse", "for c < n { c = 1 + c }", traversalBound, "N = max(0, n)"},
		// The countdown form: the four guard spellings, the one step in its three
		// spellings, the sum of the index, renamed names and the occupied symbol.
		{"func Countdown", "for i := n; i > 0; i-- { c++ }", traversalBound, "N = max(0, n)"},
		{"func AssignPost", "for i := n; i > 0; i -= 1 { c++ }", traversalBound, "N = max(0, n)"},
		{"func SpelledPost", "for i := n; i > 0; i = i - 1 { c++ }", traversalBound, "N = max(0, n)"},
		{"func AboveZero", "for i := n; 0 < i; i-- { c++ }", traversalBound, "N = max(0, n)"},
		{"func AtLeastOne", "for i := n; i >= 1; i-- { c++ }", traversalBound, "N = max(0, n)"},
		{"func OneAtLeast", "for i := n; 1 <= i; i-- { c++ }", traversalBound, "N = max(0, n)"},
		{"func CountdownPlusOne", "for i := n; i > 0; i-- { c += 1 }", traversalBound, "N = max(0, n)"},
		{"func CountdownSum", "for i := n; i > 0; i-- { c = c + 1 }", traversalBound, "N = max(0, n)"},
		{"func CountdownReversed", "for i := n; i > 0; i-- { c = 1 + c }", traversalBound, "N = max(0, n)"},
		{"func CountdownIndexSum", "for k := n; 0 < k; k-- { sum += k }", traversalBound, "N = max(0, n)"},
		{"func Descending", "for step := count; step > 0; step-- { total += step }", traversalBound,
			"N = max(0, count)"},
		{"func CountdownOwnsN", "for i := N; i > 0; i-- { c++ }", occupiedBound, "M = max(0, N)"},
		// The bare `var total int` prelude. A nonpositive limit still makes no
		// passes and a MaxInt limit still ends the countdown at the guard, so the
		// zero and overflow reasoning is the short declaration's.
		{"func VarCounted", "for step := 0; step < count; step++ { total++ }", traversalBound,
			"N = max(0, count)"},
		{"func VarConditioned", "for passes < limit { passes++ }", traversalBound, "N = max(0, limit)"},
		{"func VarCountdown", "for step := count; step > 0; step-- { digits++ }", traversalBound,
			"N = max(0, count)"},
	} {
		declaration := findResult(t, report, integerTraversalFile, analysis.TargetFunction,
			expectation.declaration)
		loop := findResult(t, report, integerTraversalFile, analysis.TargetStatement, expectation.loop)
		if declaration == nil || loop == nil {
			t.Fatalf("%s: no declaration or loop result", expectation.declaration)
		}
		for _, scope := range []struct {
			name   string
			result *analysis.Result
		}{{"declaration", declaration}, {"loop", loop}} {
			if got := describeBound(*scope.result); got != expectation.bound {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					expectation.declaration, scope.name, got, expectation.bound, scope.result.Reason)
			}
			if got := scope.result.Time.Dimension; got.Definition != expectation.definition {
				t.Errorf("%s %s: definition = %q, want %q",
					expectation.declaration, scope.name, got.Definition, expectation.definition)
			}
			if len(scope.result.Time.Evidence) == 0 {
				t.Errorf("%s %s: a supported bound carries no evidence",
					expectation.declaration, scope.name)
			}
			if len(scope.result.Time.Assumptions) != 0 {
				t.Errorf("%s %s: the proof rests on nothing outside the file: %v",
					expectation.declaration, scope.name, scope.result.Time.Assumptions)
			}
			// The declaration states the two constant measures and nothing else; the
			// loop keeps its own bound and carries no storage measure.
			if scope.name == "declaration" {
				requireLoopReuseSpace(t, expectation.declaration, scope.result.Space, integerReuse)
			} else if scope.result.Space != nil {
				t.Errorf("%s loop: carries a storage record the proof attaches to the declaration alone",
					expectation.declaration)
			}
		}
		if declaration.Time.Dimension != loop.Time.Dimension {
			t.Errorf("%s: the two scopes state different sizes: %+v and %+v",
				expectation.declaration, loop.Time.Dimension, declaration.Time.Dimension)
		}
	}
}

func TestIntegerTraversalStatesOnlyItsOwnTime(t *testing.T) {
	report, _ := analyzeSource(t, integerTraversalFile)
	for _, expectation := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func Counted"},
		{analysis.TargetStatement, "for i := 0; i < n; i++ { c++ }"},
		{analysis.TargetFunction, "func Conditioned"},
		{analysis.TargetStatement, "for i < n { i++ }"},
	} {
		result := findResult(t, report, integerTraversalFile, expectation.kind, expectation.anchor)
		if result == nil {
			t.Fatalf("no %v result for %q", expectation.kind, expectation.anchor)
		}
		// A proved declaration states its storage record, which the linear test above
		// checks in full; no other fact beside it belongs to this proof.
		scoped := *result
		scoped.Space = nil
		if carriesAForeignFact(scoped) {
			t.Errorf("%s carries a fact this proof does not establish: trips=%v cumulative=%v "+
				"halving=%v indexed=%v triangular=%v nested=%v space=%v",
				expectation.anchor, result.Trips, result.Cumulative, result.Halving, result.Indexed,
				result.Triangular, result.NestedRanges, result.Space)
		}
	}
}

func TestIntegerTraversalRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, integerTraversalFile)
	for _, anchor := range []string{
		"func Second", "func Grouped", "func Variadic", "func NamedType", "func NamedResult",
		"func (r Rank) Method", "func Generic", "func TwoStatements", "func AddsParameter",
		"func ShiftedAdd", "func ConvertedAdd", "func WritesIndex", "func WritesParameter",
		"func Started", "func Elsewhere", "func Wrapped", "func Shadowed", "func Broken",
		"func Mutate", "func Shift", "func Unrelated", "func WrongLimit",
		"func Escapes",
		"func Assigned", "func BadStride", "func BadSumStride", "func BadDestination",
		"func BadSource", "func Rebound",
		"func VarInitialized", "func VarGrouped", "func VarForeign", "func VarNonInt",
		"func VarPackage",
		"func ConditionedNoCondition", "func ConditionedWithInit", "func ConditionedWithPost",
		"func ConditionedTwoStatements", "func ConditionedInclusiveSum", "func ConditionedDecrement",
		"func ConditionedOther", "func ConditionedReversed",
		"func CountedCeiled", "func CountedSwapped",
		"func ConditionedCeiled", "func ConditionedSwapped", "func ConditionedAlien",
		"func InitReset", "func Inclusive", "func OtherLeft", "func OtherRight",
		"func AlienStart", "func ShiftedStart", "func NonpositiveGuard",
		"func TwoGuard", "func AlienGuard", "func NoPost", "func PostReversed",
		"func PostReadsParameter", "func PostWritesParameter", "func PostAssignStride",
		"func PostSpelledStride",
		"func AscendingPost", "func AlienPost", "func CountdownWritesIndex",
		"func CountdownWritesParameter", "func CountdownBadStride", "func CountdownBadSumStride",
		"func CountdownTwoStatements", "func WrongLoop",
	} {
		result := findResult(t, report, integerTraversalFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
		if result.Space != nil {
			t.Errorf("%s: a refused shape states storage: %+v", anchor, *result.Space)
		}
		if result.Cumulative != nil {
			t.Errorf("%s: a refused shape states cumulative work: %+v", anchor, *result.Cumulative)
		}
	}
	for _, expectation := range []struct{ anchor, reason string }{
		{"for i := 1; i < n; i++ { c++ }", "could not prove this loop's total cost"},
		{"for ; c < n; c++ { c++ }", "could not prove this loop's total cost"},
		{"for c <= n { c = 1 + c }", "could not prove this loop's total cost"},
		{"for range n { c += 2 }", "the total cost of this range loop is not established"},
		{"for i := range n { i++; c++ }", "the total cost of this range loop is not established"},
	} {
		loop := findResult(t, report, integerTraversalFile, analysis.TargetStatement, expectation.anchor)
		if loop == nil {
			t.Fatalf("no statement result for %q", expectation.anchor)
		}
		if got := describeBound(*loop); got != boundUnknown {
			t.Errorf("%s: loop reports %s, want it to stay unknown", expectation.anchor, got)
		}
		if !strings.Contains(loop.Reason, expectation.reason) {
			t.Errorf("%s: reason %q does not name the ordinary unknown for a loop",
				expectation.anchor, loop.Reason)
		}
	}
}

// TestIntegerTraversalFileFixedCountFunctions covers the two fixtures the fixed-count
// rule proves at the declaration level: Literal counts up to the named constant Max and
// LiteralStart counts down from it. Neither is an integer traversal — the loop's bound
// and start are constants, not the parameter — so both scopes report the dimensionless
// Θ(1) with no assumption and no foreign fact, and only the loop's own evidence words
// the direction. The anchors carry the '(' because "func Literal" is a prefix of
// "func LiteralStart" and resolves to that line first.
func TestIntegerTraversalFileFixedCountFunctions(t *testing.T) {
	report, _ := analyzeSource(t, integerTraversalFile)
	for _, expectation := range []struct {
		anchor  string
		loop    string
		advance string
		retreat string
	}{
		{"func Literal(", "for i := 0; i < Max; i++ { c++ }", "increases by one", "decreases by one"},
		{"func LiteralStart(", "for i := Max; i > 0; i-- { c++ }", "decreases by one", "increases by one"},
	} {
		for label, result := range map[string]*analysis.Result{
			"declaration": findResult(t, report, integerTraversalFile, analysis.TargetFunction, expectation.anchor),
			"loop":        findResult(t, report, integerTraversalFile, analysis.TargetStatement, expectation.loop),
		} {
			if result == nil {
				t.Fatalf("%s: no %s result", expectation.anchor, label)
			}
			if got := describeBound(*result); got != establishedBound {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					expectation.anchor, label, got, establishedBound, result.Reason)
			}
			if result.Time.Dimension != (analysis.Dimension{}) {
				t.Errorf("%s %s: dimension = %+v, want none", expectation.anchor, label, result.Time.Dimension)
			}
			if len(result.Time.Assumptions) != 0 || carriesAForeignFact(*result) {
				t.Errorf("%s %s: unexpected assumptions or additional facts: %+v",
					expectation.anchor, label, *result)
			}
		}
		evidence := strings.Join(findResult(t, report, integerTraversalFile,
			analysis.TargetStatement, expectation.loop).Time.Evidence, " ")
		if !strings.Contains(evidence, expectation.advance) || strings.Contains(evidence, expectation.retreat) {
			t.Errorf("%s: the loop does not word its direction: %s", expectation.anchor, evidence)
		}
	}
}

// integerWorkFile holds one proved traversal per supported shape, each with the loop
// and its single body statement on distinct lines, so the cumulative record's loop
// line is a fact distinct from the body's own position. Two accumulators share the
// name c, but every anchor the tests use occurs exactly once in the file, so each
// resolves to one construct. The six for-statement shapes carry their guards in both
// strict comparison directions, `i < n` and `n > s`, and the two range shapes have no
// condition of their own. The two shapes after PairCounted spell the one step as
// `count += 1` and `total = 1 + total`, the shape after SummedIndex writes the
// counted index's own post as `i = i + 1` under the reversed guard `limit > i`, and the
// two shapes after PostAssign are countdowns whose posts subtract one by assignment,
// `i -= 1` and `k = k - 1`. The refused shapes at the end name extra work, a wrong
// limit, an inclusive guard and a post that writes the index but reads another object.
const integerWorkFile = `package demo

func Counted(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		c++
	}
	return c
}

func RangedSum(n int) int {
	c := 0
	for i := range n {
		c += i
	}
	return c
}

func Conditioned(n int) int {
	s := 0
	for n > s {
		s++
	}
	return s
}

func Term(n int) int {
	prev, curr := 2, 3
	for range n {
		prev, curr = curr, prev+curr
	}
	return prev
}

func OwnsN(N int) int {
	total := 0
	for i := 0; i < N; i++ {
		total++
	}
	return total
}

func PairCounted(n int) int {
	a, b := 0, 1
	for j := 0; n > j; j++ {
		a, b = b, a+b
	}
	return a
}

func SummedCondition(n int) int {
	count := 0
	for count < n {
		count += 1
	}
	return count
}

func SummedIndex(n int) int {
	total := 0
	for k := 0; k < n; k++ {
		total = 1 + total
	}
	return total
}

func PostAssign(limit int) int {
	passes := 0
	for i := 0; limit > i; i = i + 1 {
		passes++
	}
	return passes
}

func AssignCountdown(n int) int {
	moves := 0
	for i := n; i > 0; i -= 1 {
		moves++
	}
	return moves
}

func SpelledCountdown(n int) int {
	counts := 0
	for k := n; k > 0; k = k - 1 {
		counts++
	}
	return counts
}

var other int

func ExtraWork(n int) int {
	sum := 0
	for step := 0; step < n; step++ {
		sum += step
		sum++
	}
	return sum
}

func WrongLimit(n int) int {
	work := 0
	for i := 0; i < other; i++ {
		work++
	}
	return work
}

func Inclusive(n int) int {
	steps := 0
	for steps <= n {
		steps++
	}
	return steps
}

func PostAlienRead(limit int) int {
	tally := 0
	for i := 0; limit > i; i = other + 1 {
		tally++
	}
	return tally
}
`

// TestIntegerTraversalRecordsBodyCumulativeWork verifies that the single direct body
// statement of each proved shape carries the cumulative record, that the condition
// expression of each proved for statement carries the guard record on its own node,
// and that nothing else does.
//
// Reasoning: the body record's count is the loop's own exact pass count, so the
// dimension is the very one the loop's bound carries and one symbol names the count,
// the growth and the size definition together. The loop line is the loop's physical
// start, which the multi-line fixture keeps distinct from the body's own line. The
// guard is evaluated once before every body entry and once more when it fails, so its
// count is the mathematical symbol + 1 — never a machine sum — and one even over a
// nonpositive limit, which is why its growth carries the 1 and the body's does not.
// Both strict comparison directions appear, `i < n` and `n > s`, and the two range
// shapes have no condition of their own, so no guard is synthesized for them. Three
// shapes write their post statements by assignment, `i = i + 1`, `i -= 1` and
// `k = k - 1`; each post advances or retreats its index by one and carries no record
// of its own either. The local costs stay Θ(1) and each cumulative figure is its cost
// taken over its count, with no setup term and zero body work over a nonpositive limit.
func TestIntegerTraversalRecordsBodyCumulativeWork(t *testing.T) {
	report, _ := analyzeSource(t, integerWorkFile)
	for _, expectation := range []struct {
		declaration string
		loop        string
		body        string
		guard       string
		symbol      string
		definition  string
	}{
		{"func Counted", "for i := 0; i < n; i++ {", "c++", "i < n", "N", "N = max(0, n)"},
		{"func RangedSum", "for i := range n {", "c += i", "", "N", "N = max(0, n)"},
		{"func Conditioned", "for n > s {", "s++", "n > s", "N", "N = max(0, n)"},
		{"func Term", "for range n {", "prev, curr = curr, prev+curr", "", "N", "N = max(0, n)"},
		{"func OwnsN", "for i := 0; i < N; i++ {", "total++", "i < N", "M", "M = max(0, N)"},
		{"func PairCounted", "for j := 0; n > j; j++ {", "a, b = b, a+b", "n > j", "N", "N = max(0, n)"},
		// The one step in its equivalent spellings, over a condition-only control and
		// an index-controlled loop.
		{"func SummedCondition", "for count < n {", "count += 1", "count < n", "N", "N = max(0, n)"},
		{"func SummedIndex", "for k := 0; k < n; k++ {", "total = 1 + total", "k < n", "N",
			"N = max(0, n)"},
		{"func PostAssign", "for i := 0; limit > i; i = i + 1 {", "passes++", "limit > i", "N",
			"N = max(0, limit)"},
		// The countdown's own one step in its other two spellings.
		{"func AssignCountdown", "for i := n; i > 0; i -= 1 {", "moves++", "i > 0", "N",
			"N = max(0, n)"},
		{"func SpelledCountdown", "for k := n; k > 0; k = k - 1 {", "counts++", "k > 0", "N",
			"N = max(0, n)"},
	} {
		declaration := findResult(t, report, integerWorkFile, analysis.TargetFunction, expectation.declaration)
		loop := findResult(t, report, integerWorkFile, analysis.TargetStatement, expectation.loop)
		body := findResult(t, report, integerWorkFile, analysis.TargetStatement, expectation.body)
		if declaration == nil || loop == nil || body == nil {
			t.Fatalf("%s: no declaration, loop or body result", expectation.declaration)
		}
		if declaration.Cumulative != nil {
			t.Errorf("%s: the declaration carries a cumulative record: %+v",
				expectation.declaration, *declaration.Cumulative)
		}
		if loop.Cumulative != nil {
			t.Errorf("%s: the loop carries a cumulative record: %+v", expectation.loop, *loop.Cumulative)
		}
		if body.Cumulative == nil {
			t.Fatalf("%s: the body statement carries no cumulative record", expectation.body)
		}
		record := body.Cumulative
		if record.Over != analysis.CumulativeInteger {
			t.Errorf("%s: Over = %v, want CumulativeInteger", expectation.body, record.Over)
		}
		if got := record.Over.String(); got != "integer traversal" {
			t.Errorf("%s: Over.String() = %q, want %q", expectation.body, got, "integer traversal")
		}
		if record.Loop != loop.Target.Range.Start.Line {
			t.Errorf("%s: Loop = %d, want the loop's physical line %d",
				expectation.body, record.Loop, loop.Target.Range.Start.Line)
		}
		if want := "one entry into the enclosing integer traversal loop"; record.Scope != want {
			t.Errorf("%s: Scope = %q, want %q", expectation.body, record.Scope, want)
		}
		if record.Dimension != loop.Time.Dimension {
			t.Errorf("%s: dimension %+v differs from the loop's %+v",
				expectation.body, record.Dimension, loop.Time.Dimension)
		}
		if record.Dimension.Definition != expectation.definition {
			t.Errorf("%s: definition = %q, want %q",
				expectation.body, record.Dimension.Definition, expectation.definition)
		}
		if record.Kind != analysis.Theta {
			t.Errorf("%s: Kind = %v, want Theta", expectation.body, record.Kind)
		}
		if record.Expression != expectation.symbol || record.Count != expectation.symbol {
			t.Errorf("%s: Expression = %q, Count = %q, want both %q",
				expectation.body, record.Expression, record.Count, expectation.symbol)
		}
		if record.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%s: Certainty = %v, want established", expectation.body, record.Certainty)
		}
		if len(record.Evidence) == 0 {
			t.Errorf("%s: the record carries no evidence", expectation.body)
		}
		if evidence := strings.Join(record.Evidence, " "); !strings.Contains(evidence, "nonpositive limit") {
			t.Errorf("%s: the record does not say a nonpositive limit runs the body zero times:\n%s",
				expectation.body, evidence)
		}
		if record.InnerDimension.Name != "" {
			t.Errorf("%s: the record states a second size: %+v", expectation.body, record.InnerDimension)
		}
		// The local cost is unchanged and distinct from the cumulative figure: the
		// statement keeps Θ(1) while the record adds Θ(symbol) with no setup term.
		if got := describeBound(*body); got != "Θ(1)/established" {
			t.Errorf("%s: local bound = %s, want Θ(1)/established", expectation.body, got)
		}
		if got := record.Kind.String() + "(" + record.Expression + ")"; got != "Θ("+expectation.symbol+")" {
			t.Errorf("%s: cumulative figure = %s, want Θ(%s)", expectation.body, got, expectation.symbol)
		}
		// A range shape has no condition of its own, so no guard is synthesized
		// for it; the total below pins that no expression beyond the four
		// for-statement guards carries one.
		if expectation.guard == "" {
			continue
		}
		guard := findResult(t, report, integerWorkFile, analysis.TargetExpression, expectation.guard)
		if guard == nil {
			t.Fatalf("%s: no expression result for the guard %q", expectation.declaration, expectation.guard)
		}
		if guard.Cumulative == nil {
			t.Fatalf("%s: the guard %q carries no cumulative record", expectation.declaration, expectation.guard)
		}
		guardRecord := guard.Cumulative
		if guardRecord.Over != analysis.CumulativeInteger {
			t.Errorf("%s: Over = %v, want CumulativeInteger", expectation.guard, guardRecord.Over)
		}
		if got := guardRecord.Over.String(); got != "integer traversal" {
			t.Errorf("%s: Over.String() = %q, want %q", expectation.guard, got, "integer traversal")
		}
		if guardRecord.Loop != loop.Target.Range.Start.Line {
			t.Errorf("%s: Loop = %d, want the loop's physical line %d",
				expectation.guard, guardRecord.Loop, loop.Target.Range.Start.Line)
		}
		if want := "one entry into the enclosing integer traversal loop"; guardRecord.Scope != want {
			t.Errorf("%s: Scope = %q, want %q", expectation.guard, guardRecord.Scope, want)
		}
		if guardRecord.Dimension != loop.Time.Dimension {
			t.Errorf("%s: dimension %+v differs from the loop's %+v",
				expectation.guard, guardRecord.Dimension, loop.Time.Dimension)
		}
		if guardRecord.Kind != analysis.Theta {
			t.Errorf("%s: Kind = %v, want Theta", expectation.guard, guardRecord.Kind)
		}
		if want := "1 + " + expectation.symbol; guardRecord.Expression != want {
			t.Errorf("%s: Expression = %q, want %q", expectation.guard, guardRecord.Expression, want)
		}
		if want := expectation.symbol + " + 1"; guardRecord.Count != want {
			t.Errorf("%s: Count = %q, want the mathematical %q and not a machine sum",
				expectation.guard, guardRecord.Count, want)
		}
		if guardRecord.Certainty != analysis.CertaintyEstablished {
			t.Errorf("%s: Certainty = %v, want established", expectation.guard, guardRecord.Certainty)
		}
		if guardRecord.InnerDimension.Name != "" {
			t.Errorf("%s: the record states a second size: %+v", expectation.guard, guardRecord.InnerDimension)
		}
		evidence := strings.Join(guardRecord.Evidence, " ")
		if !strings.Contains(evidence, expectation.symbol+" + 1 evaluations") {
			t.Errorf("%s: the evidence does not state the exact count %s + 1:\n%s",
				expectation.guard, expectation.symbol, evidence)
		}
		if !strings.Contains(evidence, "once more when it fails") {
			t.Errorf("%s: the evidence does not name the final failed test:\n%s", expectation.guard, evidence)
		}
		if !strings.Contains(evidence, "overflow") {
			t.Errorf("%s: the evidence does not say the counter stops before overflow:\n%s",
				expectation.guard, evidence)
		}
		// The guard's own bound is unchanged and distinct from the figure: the
		// comparison keeps Θ(1) while the record adds Θ(1 + symbol).
		if got := describeBound(*guard); got != "Θ(1)/established" {
			t.Errorf("%s: local bound = %s, want Θ(1)/established", expectation.guard, got)
		}
	}
	// The proved traversals whose post statements advance or retreat the index by
	// assignment state nothing on either post: the index's own update is not work the
	// traversal accumulates over.
	for _, anchor := range []string{"i = i + 1", "i -= 1", "k = k - 1"} {
		post := findResult(t, report, integerWorkFile, analysis.TargetStatement, anchor)
		if post == nil {
			t.Fatalf("no statement result for the post statement %q", anchor)
		}
		if post.Cumulative != nil {
			t.Errorf("the post statement %q carries a cumulative record: %+v", anchor, *post.Cumulative)
		}
	}
	// No statement or expression of the file beyond the eleven body statements and the
	// nine guards above carries a record: the range shapes synthesize none, the
	// refused shapes prove none, and no initializer or post statement carries one.
	records := 0
	for _, result := range report.Results {
		if result.Cumulative != nil {
			records++
		}
	}
	if records != 20 {
		t.Errorf("the file carries %d cumulative records, want 20: eleven body statements and nine guards",
			records)
	}
}

// TestIntegerTraversalRefusalsCarryNoBodyWork verifies that a shape the proof refuses
// gains no cumulative record on its body statement, and that the refused loops' own
// guard expressions gain none either.
//
// Reasoning: extra work breaks the one-statement prerequisite, a limit that is not the
// parameter breaks the exact count, an inclusive guard breaks the strict comparison,
// and a post that writes the index while reading another object never advances it by
// one, so none of the four reaches the record. The guard record sits behind
// the full traversal proof, so a refused shape's condition is never keyed one. Each
// refused loop stays unknown and states no figure, while its body statements keep
// their own proved Θ(1).
func TestIntegerTraversalRefusalsCarryNoBodyWork(t *testing.T) {
	report, _ := analyzeSource(t, integerWorkFile)
	for _, anchor := range []string{
		"for step := 0; step < n; step++ {",
		"for i := 0; i < other; i++ {",
		"for steps <= n {",
		"for i := 0; limit > i; i = other + 1 {",
	} {
		loop := findResult(t, report, integerWorkFile, analysis.TargetStatement, anchor)
		if loop == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*loop); got != boundUnknown {
			t.Errorf("%s: loop reports %s, want it to stay unknown", anchor, got)
		}
	}
	for _, anchor := range []string{
		"sum += step", "sum++",
		"work++",
		"steps++",
		"tally++",
		"i = other + 1",
	} {
		body := findResult(t, report, integerWorkFile, analysis.TargetStatement, anchor)
		if body == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if body.Cumulative != nil {
			t.Errorf("%s carries a cumulative record the refusals never proved: %+v",
				anchor, *body.Cumulative)
		}
		if got := describeBound(*body); got != "Θ(1)/established" {
			t.Errorf("%s: local bound = %s, want the statement's own Θ(1) to stay proved",
				anchor, got)
		}
	}
	for _, anchor := range []string{
		"step < n",
		"i < other",
		"steps <= n",
	} {
		guard := findResult(t, report, integerWorkFile, analysis.TargetExpression, anchor)
		if guard == nil {
			t.Fatalf("no expression result for %q", anchor)
		}
		if guard.Cumulative != nil {
			t.Errorf("%s carries a cumulative record the refusals never proved: %+v",
				anchor, *guard.Cumulative)
		}
	}
}

// integerCountdownWorkFile holds one proved countdown per accumulator shape, with the
// loop and its single body statement on distinct lines, plus one ascending traversal
// beside them so a test can compare the two directions' evidence in one report.
const integerCountdownWorkFile = `package demo

func Countdown(n int) int {
	c := 0
	for i := n; i > 0; i-- {
		c++
	}
	return c
}

func IndexSum(k0 int) int {
	sum := 0
	for k := k0; 1 <= k; k-- {
		sum += k
	}
	return sum
}

func OwnsN(N int) int {
	total := 0
	for step := N; step >= 1; step-- {
		total++
	}
	return total
}

func Upward(n int) int {
	c := 0
	for i := 0; i < n; i++ {
		c++
	}
	return c
}
`

// TestIntegerCountdownEvidenceDescribesTheDescent verifies that a proved countdown's
// loop and guard evidence describes the index decreasing to zero, that the body and the
// guard keep their exact counts and cumulative figures, and that an ascending traversal
// in the same report keeps the upward clauses untouched.
//
// Reasoning: the pass count is max(0, n) in either direction, so the body's count and
// growth are that size with no setup term, and the guard's is the mathematical
// n + 1. Only the two clauses about where the index comes to rest are directional: a
// descending loop says the index stops at zero, never that it ends strictly below the
// limit, never that it starts at zero, and never that it increases toward the limit.
func TestIntegerCountdownEvidenceDescribesTheDescent(t *testing.T) {
	report, _ := analyzeSource(t, integerCountdownWorkFile)
	for _, expectation := range []struct {
		declaration string
		loop        string
		body        string
		guard       string
		symbol      string
	}{
		{"func Countdown", "for i := n; i > 0; i-- {", "c++", "i > 0", "N"},
		{"func IndexSum", "for k := k0; 1 <= k; k-- {", "sum += k", "1 <= k", "N"},
		{"func OwnsN", "for step := N; step >= 1; step-- {", "total++", "step >= 1", "M"},
	} {
		body := findResult(t, report, integerCountdownWorkFile, analysis.TargetStatement, expectation.body)
		loop := findResult(t, report, integerCountdownWorkFile, analysis.TargetStatement, expectation.loop)
		guard := findResult(t, report, integerCountdownWorkFile, analysis.TargetExpression, expectation.guard)
		if body == nil || loop == nil || guard == nil {
			t.Fatalf("%s: no body, loop or guard result", expectation.declaration)
		}
		if body.Cumulative == nil {
			t.Fatalf("%s: the body statement carries no cumulative record", expectation.body)
		}
		if got := body.Cumulative.Count; got != expectation.symbol {
			t.Errorf("%s: body count = %q, want the exact %q", expectation.body, got, expectation.symbol)
		}
		if got := body.Cumulative.Expression; got != expectation.symbol {
			t.Errorf("%s: body growth = %q, want Θ(%s)", expectation.body, got, expectation.symbol)
		}
		if got := body.Cumulative.Loop; got != loop.Target.Range.Start.Line {
			t.Errorf("%s: body Loop = %d, want the loop's physical line %d",
				expectation.body, got, loop.Target.Range.Start.Line)
		}
		if guard.Cumulative == nil {
			t.Fatalf("%s: the guard %q carries no cumulative record",
				expectation.declaration, expectation.guard)
		}
		if got := guard.Cumulative; got.Count != expectation.symbol+" + 1" ||
			got.Expression != "1 + "+expectation.symbol {
			t.Errorf("%s: the guard %q does not state the exact count %s + 1 over Θ(1 + %s): %+v",
				expectation.declaration, expectation.guard, expectation.symbol, expectation.symbol, got)
		}
		// The descent, the zero and maximum limits, and none of the upward claims.
		joined := append([]string{}, loop.Time.Evidence...)
		joined = append(joined, guard.Cumulative.Evidence...)
		joined = append(joined, body.Cumulative.Evidence...)
		evidence := strings.Join(joined, " ")
		for _, want := range []string{"counts down from the limit", "stops it exactly at zero",
			"the index never leaves the limit it started at", "skips the body for a nonpositive limit",
			"cannot overflow even when the limit is the fixed-width integer's maximum value"} {
			if !strings.Contains(evidence, want) {
				t.Errorf("%s: the evidence does not say %q:\n%s", expectation.declaration, want, evidence)
			}
		}
		for _, unwanted := range []string{"strictly below the limit", "starts at zero",
			"reaches that limit exactly", "advancing it cannot overflow"} {
			if strings.Contains(evidence, unwanted) {
				t.Errorf("%s: the descending evidence claims %q:\n%s",
					expectation.declaration, unwanted, evidence)
			}
		}
	}
	// The ascending traversal beside them keeps the upward clauses, so the direction
	// selects the wording rather than replacing it.
	loop := findResult(t, report, integerCountdownWorkFile, analysis.TargetStatement, "for i := 0; i < n; i++ {")
	guard := findResult(t, report, integerCountdownWorkFile, analysis.TargetExpression, "i < n")
	if loop == nil || guard == nil {
		t.Fatal("no result for the ascending traversal")
	}
	if guard.Cumulative == nil {
		t.Fatal("the ascending guard carries no cumulative record")
	}
	joined := append([]string{}, loop.Time.Evidence...)
	joined = append(joined, guard.Cumulative.Evidence...)
	evidence := strings.Join(joined, " ")
	for _, want := range []string{"strictly below the limit", "reaches that limit exactly",
		"starts at zero"} {
		if !strings.Contains(evidence, want) {
			t.Errorf("the ascending evidence lost %q:\n%s", want, evidence)
		}
	}
	if strings.Contains(evidence, "counts down from the limit") {
		t.Errorf("the ascending evidence describes a descent:\n%s", evidence)
	}
}
