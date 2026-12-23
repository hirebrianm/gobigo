package analysis_test

import (
	"go/ast"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// Each declaration occupies one line so tests can locate both scopes.
const indexedSumFile = `package demo

type Grid []int

func Sum(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func Add(values []int) int { total := 0; for k := 0; k < len(values); k++ { total += values[k] }; return total }

// Supported with a collision: the parameter owns n, so the size is stated in m.
func Count(n []int) int { total := 0; for i := 0; i < len(n); i++ { total += n[i] }; return total }

// Refused signatures: a receiver, a type parameter, a named slice type, a second name
// in the one field, and a result that is not plain int.
func (g Grid) Own() int { total := 0; for i := 0; i < len(g); i++ { total += g[i] }; return total }
func Generic[T ~[]int](xs T) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func NamedSlice(xs Grid) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func Paired(xs, ys []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func Words(xs []int) string { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return "sum" }

// Refused bodies and declarations: other work in the body, a reset of the accumulator
// or of the index, a write to the slice, a reassignment of it, an unrelated return, a
// wrong element, a changed guard or post, and a declaration the checker reported a
// problem in.
func Worked(xs []int) int { size := len(xs); total := 0; for i := 0; i < size; i++ { total += xs[i] }; return total }
func ResetTotal(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total = 0; total += xs[i] }; return total }
func ResetIndex(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { i = 0; total += xs[i] }; return total }
func Written(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i]; xs[i] = 0 }; return total }
func Reassigned(xs []int) int { xs = xs[:0]; total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func Unrelated(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return 0 }
func Shifted(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i+1] }; return total }
func Ceiled(xs []int) int { total := 0; for i := 0; i <= len(xs); i++ { total += xs[i] }; return total }
func Strided(xs []int) int { total := 0; for i := 0; i < len(xs); i += 2 { total += xs[i] }; return total }
func Broken(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total + missing }

func Assigned(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total = xs[i] }; return total }
func OtherTotal(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { i += xs[i] }; return total }
func IllTyped(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] + "s" }; return total }

// Never charged a constant: Sum's own bound grows, so a caller of it stays unknown.
func Wrapper(xs []int) int { return Sum(xs) }
`

// indexedSumShadowFile is the one fixture whose own file shadows the built-in len, so
// the guard no longer reads a length and neither scope is proved.
const indexedSumShadowFile = `package demo

func len(values []int) int { return 0 }

func Sum(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
`

func TestIndexedSumStatesBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, indexedSumFile)
	for _, expectation := range []struct {
		anchor string
		name   string
		symbol string
	}{
		{"func Sum(", "xs", "n"},
		{"func Add(", "values", "n"},
		{"func Count(", "n", "m"},
	} {
		definition := analysis.Dimension{
			Name:       expectation.name,
			Symbol:     expectation.symbol,
			Definition: expectation.symbol + " = len(" + expectation.name + ")",
		}
		scopes := []struct {
			scope  string
			result analysis.Result
		}{
			{"declaration", resultAt(t, report, indexedSumFile, expectation.anchor)},
			{"loop", loopResultAt(t, report, indexedSumFile, expectation.anchor)},
		}
		for _, scope := range scopes {
			label := expectation.anchor + " " + scope.scope
			if got := describeBound(scope.result); got != "Θ(1 + "+expectation.symbol+")/conditional" {
				t.Errorf("%s: bound = %s, want Θ(1 + %s)/conditional", label, got, expectation.symbol)
			}
			if scope.result.Time.Dimension != definition {
				t.Errorf("%s: dimension = %+v, want %+v", label, scope.result.Time.Dimension, definition)
			}
			if len(scope.result.Time.Assumptions) != 1 || scope.result.Time.Assumptions[0] != lenAssumption {
				t.Errorf("%s: assumptions = %v, want exactly one built-in precondition",
					label, scope.result.Time.Assumptions)
			}
			if len(scope.result.Time.Evidence) == 0 {
				t.Errorf("%s: a supported bound carries no evidence", label)
			}
			if carriesAForeignFact(scope.result) {
				t.Errorf("%s: carries a fact this proof does not establish", label)
			}
		}
	}
}

func TestIndexedSumRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, indexedSumFile)
	for _, anchor := range []string{
		"func (g Grid) Own", "func Generic[", "func NamedSlice(", "func Paired(", "func Words(",
		"func Worked(", "func ResetTotal(", "func ResetIndex(", "func Written(", "func Reassigned(",
		"func Unrelated(", "func Shifted(", "func Ceiled(", "func Strided(", "func Broken(",
		"func Assigned(", "func OtherTotal(", "func IllTyped(",
	} {
		for _, scope := range []struct {
			scope  string
			result analysis.Result
		}{
			{"declaration", resultAt(t, report, indexedSumFile, anchor)},
			{"loop", loopResultAt(t, report, indexedSumFile, anchor)},
		} {
			if got := describeBound(scope.result); got != boundUnknown {
				t.Errorf("%s %s: bound = %s, want it to stay unknown", anchor, scope.scope, got)
			}
		}
	}

	shadowed, _ := analyzeSource(t, indexedSumShadowFile)
	shadow := []struct {
		scope  string
		result analysis.Result
	}{
		{"declaration", resultAt(t, shadowed, indexedSumShadowFile, "func Sum(")},
		{"loop", loopResultAt(t, shadowed, indexedSumShadowFile, "func Sum(")},
	}
	for _, scope := range shadow {
		if got := describeBound(scope.result); got != boundUnknown {
			t.Errorf("the shadowed %s: bound = %s, want it to stay unknown", scope.scope, got)
		}
	}
}

// TestIndexedSumGuardSpelling covers the indexed sum header's strict comparison in its
// two spellings, against the canonical control and the near misses beside them.
//
// Reasoning: `i < len(xs)` and `len(xs) > i` test the same strict upper bound, so both
// spellings prove the same conditional Θ(1 + n) with the same dimension and precondition.
func TestIndexedSumGuardSpelling(t *testing.T) {
	for _, testCase := range []struct {
		loop string
		want string
	}{
		{"for i := 0; i < len(xs); i++ { total += xs[i] }", "Θ(1 + n)/conditional"},
		{"for i := 0; len(xs) > i; i++ { total += xs[i] }", "Θ(1 + n)/conditional"},
		{"for i := 0; len(xs) >= i; i++ { total += xs[i] }", boundUnknown},
		{"for i := 0; len(xs) < i; i++ { total += xs[i] }", boundUnknown},
		{"for i := 0; i <= len(xs); i++ { total += xs[i] }", boundUnknown},
		{"for i := 0; len(other) > i; i++ { total += xs[i] }", boundUnknown},
	} {
		src := decl("var other []int",
			"func Sum(xs []int) int { total := 0; "+testCase.loop+"; return total }")
		report, _ := analyzeSource(t, src)
		for _, scope := range []struct {
			name   string
			result analysis.Result
		}{
			{"declaration", wantResult(t, report, src, analysis.TargetFunction, "func Sum(")},
			{"loop", loopResultAt(t, report, src, "func Sum(")},
		} {
			if got := describeBound(scope.result); got != testCase.want {
				t.Errorf("%s %s: bound = %s, want %s\n  reason: %s",
					testCase.loop, scope.name, got, testCase.want, scope.result.Reason)
			}
			if testCase.want != boundUnknown && len(scope.result.Time.Assumptions) != 1 {
				t.Errorf("%s %s: assumptions = %v, want exactly one built-in precondition",
					testCase.loop, scope.name, scope.result.Time.Assumptions)
			}
		}
	}
}

func TestIndexedSumIsNeverAConstantWrapper(t *testing.T) {
	report, _ := analyzeSource(t, indexedSumFile)
	if got := describeBound(resultAt(t, report, indexedSumFile, "func Wrapper(")); got != boundUnknown {
		t.Errorf("the wrapper reports %s, want it to stay unknown", got)
	}
}

func loopResultAt(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	line, _ := positionOf(t, src, anchor)
	for _, result := range report.Results {
		if _, ok := result.Target.Node.(*ast.ForStmt); ok && result.Target.Range.Start.Line == line {
			return result
		}
	}
	t.Fatalf("no loop result on the line of %q", anchor)
	return analysis.Result{}
}
