package analysis_test

import (
	"go/ast"
	"strings"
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

// Reverse sum: the fresh index starts at len(xs) and counts down, reading xs[i-1].
func Reverse(xs []int) int { total := 0; for i := len(xs); i > 0; i-- { total += xs[i-1] }; return total }

// Reverse sum, inclusive: the fresh index starts at the last valid position and counts
// down through zero, reading xs[k] itself.
func Backward(xs []int) int { total := 0; for k := len(xs) - 1; k >= 0; k-- { total += xs[k] }; return total }

// The same three headers with the accumulator declared bare, which the language starts
// at zero. Renamed names keep each declaration's text unique in this file.
func VarSum(xs []int) int { var total int; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func VarReverse(xs []int) int { var total int; for i := len(xs); i > 0; i-- { total += xs[i-1] }; return total }
func VarBackward(xs []int) int { var total int; for k := len(xs) - 1; k >= 0; k-- { total += xs[k] }; return total }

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

// Refused preludes: the bare var declaration is the one spelling the rule adds beside the
// short form, so an initializer of any value, a grouped declaration and a return that is
// not the accumulator each leave every header unproved.
func VarInitialized(xs []int) int { var total int = 5; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func VarGrouped(xs []int) int { var (total int); for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func VarUnrelated(xs []int) int { var total int; for i := 0; i < len(xs); i++ { total += xs[i] }; return len(xs) }

func Assigned(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total = xs[i] }; return total }
func OtherTotal(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { i += xs[i] }; return total }
func IllTyped(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] + "s" }; return total }

// Never charged a constant: the sums' own bounds grow, so a caller of either stays unknown.
func Wrapper(xs []int) int { return Sum(xs) }
func ReverseWrapper(xs []int) int { return Reverse(xs) }
`

// indexedSumShadowFile is the one fixture whose own file shadows the built-in len, so
// neither guard nor initializer reads a length and no scope is proved.
const indexedSumShadowFile = `package demo

func len(values []int) int { return 0 }

func Sum(xs []int) int { total := 0; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
func Reverse(xs []int) int { total := 0; for i := len(xs); i > 0; i-- { total += xs[i-1] }; return total }
func Backward(xs []int) int { total := 0; for k := len(xs) - 1; k >= 0; k-- { total += xs[k] }; return total }
func VarSum(xs []int) int { var total int; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
`

// indexedSumAliasFile is the fixture whose own package rebinds the predeclared int, so the
// bare `var total int` names fixed-width int32 storage and the declaration holds no plain
// int accumulator. Every declaration in it still type checks, so the refusal is of the
// proof and not of the fixture.
const indexedSumAliasFile = `package demo

type int = int32

func Sum(xs []int) int { var total int; for i := 0; i < len(xs); i++ { total += xs[i] }; return total }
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
		{"func Reverse(", "xs", "n"},
		{"func Backward(", "xs", "n"},
		// The same three headers over the bare `var total int` prelude.
		{"func VarSum(", "xs", "n"},
		{"func VarReverse(", "xs", "n"},
		{"func VarBackward(", "xs", "n"},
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
			// Every header states what an empty input costs, whichever spelling the
			// accumulator takes.
			if scope.scope == "loop" &&
				!strings.Contains(strings.Join(scope.result.Time.Evidence, " "), "nil or empty slice") {
				t.Errorf("%s: the loop evidence does not state the empty input case", label)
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
		"func VarInitialized(", "func VarGrouped(", "func VarUnrelated(",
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
	for _, anchor := range []string{"func Sum(", "func Reverse(", "func Backward(", "func VarSum("} {
		for _, scope := range []struct {
			scope  string
			result analysis.Result
		}{
			{"declaration", resultAt(t, shadowed, indexedSumShadowFile, anchor)},
			{"loop", loopResultAt(t, shadowed, indexedSumShadowFile, anchor)},
		} {
			if got := describeBound(scope.result); got != boundUnknown {
				t.Errorf("the shadowed %s %s: bound = %s, want it to stay unknown", anchor, scope.scope, got)
			}
		}
	}

	// A package-level alias of the predeclared int makes the bare prelude name storage
	// that is not int, which the accumulator check refuses on the resolved type.
	aliased, _ := analyzeSource(t, indexedSumAliasFile)
	if aliased.IllTyped {
		t.Fatalf("the aliased fixture was expected to type check:\n%v", aliased.TypeErrors)
	}
	for _, scope := range []struct {
		scope  string
		result analysis.Result
	}{
		{"declaration", resultAt(t, aliased, indexedSumAliasFile, "func Sum(")},
		{"loop", loopResultAt(t, aliased, indexedSumAliasFile, "func Sum(")},
	} {
		if got := describeBound(scope.result); got != boundUnknown {
			t.Errorf("the aliased %s: bound = %s, want it to stay unknown", scope.scope, got)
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

// TestIndexedSumCountdownHeader covers the reverse indexed sum's header: the four
// positive-guard spellings and the one-step decrement in its three spellings against
// the near misses beside them.
//
// Reasoning: for a positive i <= len(xs), 0 <= i-1 < len(xs), so every pass reads in
// bounds and reaches the next lower index, and the guard stops the index at zero, so it
// never wraps. A guard of i >= 0 or i > 1, an initializer that is not len(xs), a
// reversed subtraction, a stride other than one, an xs[i] read, an offset, another
// object or a partial update each breaks that argument.
func TestIndexedSumCountdownHeader(t *testing.T) {
	for _, testCase := range []struct {
		loop string
		want string
	}{
		{"for i := len(xs); i > 0; i-- { total += xs[i-1] }", "Θ(1 + n)/conditional"},
		{"for i := len(xs); 0 < i; i-- { total += xs[i-1] }", "Θ(1 + n)/conditional"},
		{"for i := len(xs); i >= 1; i-- { total += xs[i-1] }", "Θ(1 + n)/conditional"},
		{"for i := len(xs); 1 <= i; i-- { total += xs[i-1] }", "Θ(1 + n)/conditional"},
		{"for i := len(xs); i >= 0; i-- { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); i > 1; i-- { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); len(xs) > i; i-- { total += xs[i-1] }", boundUnknown},
		{"for i := 0; i > 0; i-- { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); i > 0; i -= 1 { total += xs[i-1] }", "Θ(1 + n)/conditional"},
		{"for i := len(xs); i > 0; i = i - 1 { total += xs[i-1] }", "Θ(1 + n)/conditional"},
		{"for i := len(xs); i > 0; i = 1 - i { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); i > 0; i -= 2 { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); i > 0; i = i - 2 { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); i > 0; total-- { total += xs[i-1] }", boundUnknown},
		{"for i := len(xs); i > 0; i-- { total += xs[i] }", boundUnknown},
		{"for i := len(xs); i > 0; i-- { total += xs[i-2] }", boundUnknown},
		{"for i := len(xs); i > 0; i-- { total += other[i-1] }", boundUnknown},
		{"for i := len(xs); i > 0; i-- { total = xs[i-1] }", boundUnknown},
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

// TestIndexedSumInclusiveHeader covers the reverse indexed sum's header: the two
// nonnegative-guard spellings against the near misses beside them.
//
// Reasoning: for 0 <= i <= len(xs) - 1 the read xs[i] is in bounds, and the guard stops
// the index at -1, so the decrement never wraps even where len(xs) is the integer type's
// maximum and the start is one below it. A start that is not len(xs) - 1, a reversed
// subtraction, a stride other than one, an offset read, another object or a post over
// another index each breaks that argument, so each stays unknown.
func TestIndexedSumInclusiveHeader(t *testing.T) {
	for _, testCase := range []struct {
		loop string
		want string
	}{
		{"for k := len(xs) - 1; k >= 0; k-- { total += xs[k] }", "Θ(1 + n)/conditional"},
		{"for k := len(xs) - 1; 0 <= k; k-- { total += xs[k] }", "Θ(1 + n)/conditional"},
		{"for k := len(xs) - 1; k >= 0; k -= 1 { total += xs[k] }", "Θ(1 + n)/conditional"},
		{"for k := len(xs) - 1; k >= 0; k = k - 1 { total += xs[k] }", "Θ(1 + n)/conditional"},
		{"for k := len(xs); k >= 0; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 2; k >= 0; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(other) - 1; k >= 0; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k > 0; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k > -1; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k <= 0; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 1; k-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k++ { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k = 1 - k { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k -= 2 { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k = k - 2 { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; otherIndex-- { total += xs[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k-- { total += xs[k-1] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k-- { total += other[k] }", boundUnknown},
		{"for k := len(xs) - 1; k >= 0; k-- { total = xs[k] }", boundUnknown},
	} {
		src := decl("var other []int", "var otherIndex int",
			"func Sum(xs []int) int { total := 0; "+testCase.loop+"; return total }")
		report, _ := analyzeSource(t, src)
		// Every row has to type check, so a refused row is a refusal of the proof and
		// a proved row rests on well-typed source rather than on a broken fixture.
		if report.IllTyped {
			t.Errorf("%s: the fixture was expected to type check:\n%v", testCase.loop, report.TypeErrors)
		}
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

// TestIndexedSumCountdownEvidenceDescribesTheDescent verifies that each descending sum's
// loop evidence states the in-bounds access, the safe descent, the no-wrap guard and the
// no-reads empty case, and that the forward sum beside them keeps the ascending wording.
func TestIndexedSumCountdownEvidenceDescribesTheDescent(t *testing.T) {
	report, _ := analyzeSource(t, indexedSumFile)
	forward := loopResultAt(t, report, indexedSumFile, "func Sum(")
	for _, anchor := range []string{"func Reverse(", "func Backward("} {
		evidence := strings.Join(loopResultAt(t, report, indexedSumFile, anchor).Time.Evidence, " ")
		for _, want := range []string{"selects a position from zero through len(xs) - 1",
			"reaches the next lower index", "cannot wrap", "performs no reads"} {
			if !strings.Contains(evidence, want) {
				t.Errorf("the descending evidence of %s does not say %q:\n%s", anchor, want, evidence)
			}
		}
		if strings.Contains(evidence, "advances from zero by one") {
			t.Errorf("the descending evidence of %s claims an ascent:\n%s", anchor, evidence)
		}
	}
	// The clauses above hold for both descending headers, so each header also has to say
	// where its own index starts and stops: neither one may pass for the other's wording.
	for _, pinned := range []struct {
		anchor string
		phrase string
	}{
		{"func Reverse(", "starts at len(xs) and"},
		{"func Reverse(", "stops the index at zero"},
		{"func Backward(", "starts at len(xs) - 1"},
		{"func Backward(", "stops the index at -1"},
	} {
		evidence := strings.Join(loopResultAt(t, report, indexedSumFile, pinned.anchor).Time.Evidence, " ")
		if !strings.Contains(evidence, pinned.phrase) {
			t.Errorf("the descending evidence of %s does not say %q:\n%s",
				pinned.anchor, pinned.phrase, evidence)
		}
	}
	ascending := strings.Join(forward.Time.Evidence, " ")
	if !strings.Contains(ascending, "advances from zero by one") {
		t.Errorf("the ascending evidence lost its direction:\n%s", ascending)
	}
}

// TestIndexedSumCountdownEvidenceNamesNoIndex checks that neither descending header's
// evidence hard-codes the index or the access: a slice parameter named i with an index
// named k must not be described as reading i[i-1], i[k-1], i[i] or i[k].
func TestIndexedSumCountdownEvidenceNamesNoIndex(t *testing.T) {
	const src = `package demo
func Sum(i []int) int { total := 0; for k := len(i); k > 0; k-- { total += i[k-1] }; return total }
func Backward(i []int) int { total := 0; for k := len(i) - 1; k >= 0; k-- { total += i[k] }; return total }
`
	report, _ := analyzeSource(t, src)
	for _, anchor := range []string{"func Sum(", "func Backward("} {
		loop := loopResultAt(t, report, src, anchor)
		if got := describeBound(loop); got != "Θ(1 + n)/conditional" {
			t.Fatalf("the descending %s with names i and k: bound = %s, want a conditional linear bound",
				anchor, got)
		}
		evidence := strings.Join(loop.Time.Evidence, " ")
		if !strings.Contains(evidence, "len(i)") {
			t.Errorf("the %s evidence does not name the slice:\n%s", anchor, evidence)
		}
		if strings.Contains(evidence, "i[i-1]") || strings.Contains(evidence, "i[k-1]") ||
			strings.Contains(evidence, "i[i]") || strings.Contains(evidence, "i[k]") ||
			strings.Contains(evidence, "index i ") || strings.Contains(evidence, "index k ") {
			t.Errorf("the %s evidence claims a hard-coded index:\n%s", anchor, evidence)
		}
	}
}

func TestIndexedSumIsNeverAConstantWrapper(t *testing.T) {
	report, _ := analyzeSource(t, indexedSumFile)
	for _, anchor := range []string{"func Wrapper(", "func ReverseWrapper("} {
		if got := describeBound(resultAt(t, report, indexedSumFile, anchor)); got != boundUnknown {
			t.Errorf("%s reports %s, want it to stay unknown", anchor, got)
		}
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
