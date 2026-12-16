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
)

// integerTraversalFile holds one fixture per supported and refused shape of the whole
// declaration, each on one line so the shape it pins is readable at a glance.
const integerTraversalFile = `package demo

type Rank int

type MyInt int

const Max = 4

func Counted(n int) int { c := 0; for i := 0; i < n; i++ { c++ }; return c }
func CountedAdd(n int) int { c := 0; for i := 0; i < n; i++ { c += i }; return c }
func Ranged(n int) int { c := 0; for range n { c++ }; return c }
func RangedSum(n int) int { c := 0; for i := range n { c += i }; return c }
func Conditioned(n int) int { i := 0; for i < n { i++ }; return i }

func Renamed(count int) int { sum := 0; for step := 0; step < count; step++ { sum += step }; return sum }
func OwnsN(N int) int { c := 0; for i := 0; i < N; i++ { c++ }; return c }
func ConditionedN(N int) int { i := 0; for i < N { i++ }; return i }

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
func BadIndex(n int) int { c := 0; for range n { c += 1 }; return c }
func Rebound(n int) int { c := 0; for n := 0; n < n; n++ { c++ }; return c }
func Literal(n int) int { c := 0; for i := 0; i < Max; i++ { c++ }; return c }

func ConditionedNoCondition(n int) int { c := 0; for { c++ }; return c }
func ConditionedWithInit(n int) int { c := 0; for i := 0; i < n; { c++ }; return c }
func InitReset(n int) int { c := 0; for c = -n; c < n; { c++ }; return c }
func Inclusive(n int) int { c := 0; for c <= n { c++ }; return c }
func OtherLeft(n int) int { c := 0; for other < n { c++ }; return c }
func OtherRight(n int) int { c := 0; for c < other { c++ }; return c }
func ConditionedWithPost(n int) int { c := 0; for ; c < n; c++ { c++ }; return c }
func ConditionedTwoStatements(n int) int { c := 0; for c < n { c++; c++ }; return c }
func ConditionedAdd(n int) int { c := 0; for c < n { c += 1 }; return c }
func ConditionedDecrement(n int) int { c := 0; for c < n { c-- }; return c }
func ConditionedOther(n int) int { c := 0; for c < n { other++ }; return c }
func ConditionedReversed(n int) int { c := 0; for n < c { c++ }; return c }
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
			if scope.result.Space != nil {
				t.Errorf("%s %s: unexpected space measure", expectation.declaration, scope.name)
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
		if carriesAForeignFact(*result) {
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
		"func Literal", "func Mutate", "func Shift", "func Unrelated", "func WrongLimit",
		"func Assigned", "func BadIndex", "func Rebound",
		"func ConditionedNoCondition", "func ConditionedWithInit", "func ConditionedWithPost",
		"func ConditionedTwoStatements", "func ConditionedAdd", "func ConditionedDecrement",
		"func ConditionedOther", "func ConditionedReversed",
		"func InitReset", "func Inclusive", "func OtherLeft", "func OtherRight",
	} {
		result := findResult(t, report, integerTraversalFile, analysis.TargetFunction, anchor)
		if result == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, result.Reason)
		}
	}
	for _, expectation := range []struct{ anchor, reason string }{
		{"for i := 1; i < n; i++ { c++ }", "could not prove this loop's total cost"},
		{"for ; c < n; c++ { c++ }", "could not prove this loop's total cost"},
		{"for c < n { c += 1 }", "could not prove this loop's total cost"},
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
