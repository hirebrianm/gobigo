package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The two equations the reference pair's derivation states, in the reference's own
// names. The first sums comparisons and the second adds the constant work per
// comparison to the setup and the linear overhead.
var referenceDerivation = []string{
	"Σ(0 ≤ i < n) (n - i - 1) = n·(n - 1)/2",
	"Θ(1 + n + n·(n - 1)/2) = Θ(1 + n²)",
}

// TestTriangularDerivationStatesThePairEquations covers the positive half.
//
// Reasoning: the derivation belongs to the proved pair alone, so it is stated once,
// on the outer loop's own result, in the source's own names, and every other result of
// the same file states nothing. A renamed declaration carries its own names, and a
// Unicode one carries its own letters, because the fact states every figure over the
// identifiers the checker matched.
func TestTriangularDerivationStatesThePairEquations(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		src    string
		anchor string
		want   []string
	}{
		{"the reference names", triangularFixture(), triangularOuter, referenceDerivation},
		{"every name replaced", triangularRenamed, "for left := 0; left < total; left++ {", []string{
			"Σ(0 ≤ left < total) (total - left - 1) = total·(total - 1)/2",
			"Θ(1 + total + total·(total - 1)/2) = Θ(1 + total²)",
		}},
		{"the Unicode names", triangularUnicode, "for 甲 := 0; 甲 < 长度; 甲++ {", []string{
			"Σ(0 ≤ 甲 < 长度) (长度 - 甲 - 1) = 长度·(长度 - 1)/2",
			"Θ(1 + 长度 + 长度·(长度 - 1)/2) = Θ(1 + 长度²)",
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			outer := resultAt(t, report, testCase.src, testCase.anchor)
			got, ok := outer.TriangularDerivation()
			if !ok {
				t.Fatalf("the outer loop states no derivation:\n%s", dumpResults(report))
			}
			if !slices.Equal(got, testCase.want) {
				t.Errorf("the derivation states %q, want %q", got, testCase.want)
			}
			state := 0
			for _, result := range report.Results {
				if _, ok := result.TriangularDerivation(); ok {
					state++
					if state > 1 || result.Target.Node != outer.Target.Node {
						t.Errorf("a result that is not the outer loop states a derivation:\n%s",
							dumpResults(report))
					}
				}
			}
			if state != 1 {
				t.Errorf("the file states %d derivations, want one", state)
			}
		})
	}
}

// TestTriangularDerivationRefusesWhatItCannotState covers the refusals.
//
// Reasoning: a derivation is a claim that the counts and the proved time agree, so it
// is withheld wherever that agreement cannot be shown. A counted loop whose time was
// never proved, a fact whose size is not the bound's dimension, a fact with a gap in
// what the equations are written with, a bound of another growth class or certainty,
// and a target that is not a loop statement each state nothing.
func TestTriangularDerivationRefusesWhatItCannotState(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)
	outer := resultAt(t, report, src, triangularOuter)
	decl := resultAt(t, report, src, "func CountEqualPairs")

	cases := []struct {
		name string
		edit func(*analysis.Result)
	}{
		{"the time was never proved", func(result *analysis.Result) {
			result.Time = analysis.Bound{}
			result.Reason = "the analysis could not prove this loop's total cost from its control flow and body"
		}},
		{"the fact states another size", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Size.Symbol = "m"
			fact.Size.Definition = "m = len(values)"
			result.Triangular = &fact
		}},
		{"the summed count is blank", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.PairIterations = "  "
			result.Triangular = &fact
		}},
		{"the outer index is blank", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Outer = ""
			result.Triangular = &fact
		}},
		{"the fact is not conditional", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Certainty = analysis.CertaintyEstablished
			result.Triangular = &fact
		}},
		{"the precondition is missing", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Assumptions = nil
			result.Triangular = &fact
		}},
		{"the evidence is missing", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Evidence = nil
			result.Triangular = &fact
		}},
		{"the bound is not triangular", func(result *analysis.Result) {
			result.Time.Growth = analysis.GrowthLinear
			result.Time.Expression = "1 + n"
		}},
		{"the bound is established", func(result *analysis.Result) {
			result.Time.Certainty = analysis.CertaintyEstablished
			result.Time.Assumptions = nil
		}},
		{"the target is the declaration", func(result *analysis.Result) {
			result.Target = decl.Target
			result.Kind = analysis.TargetFunction
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result := outer
			testCase.edit(&result)
			if lines, ok := result.TriangularDerivation(); ok {
				t.Errorf("a result in this state states the derivation %q", lines)
			}
		})
	}

	// A result with no target at all states nothing either.
	if lines, ok := (analysis.Result{Triangular: outer.Triangular, Time: outer.Time}).TriangularDerivation(); ok {
		t.Errorf("a target-less result states the derivation %q", lines)
	}
}

// Vary each count and target independently of the valid time proof.
func TestTriangularDerivationRequiresMatchingTargetAndCounts(t *testing.T) {
	src := triangularFixture()
	report, _ := analyzeSource(t, src)
	outer := resultAt(t, report, src, triangularOuter)
	inner := resultAt(t, report, src, triangularInner)

	cases := []struct {
		name string
		edit func(*analysis.Result)
	}{
		{"the target is the inner loop of the same pair", func(result *analysis.Result) {
			result.Target, result.Kind = inner.Target, inner.Kind
		}},
		{"the kind is not a statement", func(result *analysis.Result) {
			result.Kind = analysis.TargetExpression
		}},
		{"the outer index is the blank identifier", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Outer = "_"
			result.Triangular = &fact
		}},
		{"the size and the outer index collide", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Outer = fact.Size.Symbol
			result.Triangular = &fact
		}},
		{"the scope is another scope", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.Scope = "per invocation"
			result.Triangular = &fact
		}},
		{"the inner count is missing", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.InnerIterations = ""
			result.Triangular = &fact
		}},
		{"the inner count is wrong", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.InnerIterations = "n - i"
			result.Triangular = &fact
		}},
		{"the outer count is wrong", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.OuterIterations = "n + 1"
			result.Triangular = &fact
		}},
		{"the summed comparison count is fabricated", func(result *analysis.Result) {
			fact := *result.Triangular
			fact.PairIterations = "0"
			result.Triangular = &fact
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result := outer
			testCase.edit(&result)
			if lines, ok := result.TriangularDerivation(); ok {
				t.Errorf("this state states the derivation %q", lines)
			}
		})
	}
}

// TestTriangularDerivationNamesTheSumAndTheSimplification keeps the two halves of the
// derivation in their own order.
//
// Reasoning: the first equation sums comparisons and never matches, and the second
// simplifies the summed figure plus the overhead into the proved bound. Reading either
// half backwards would state a different claim, so the order and the shape are pinned.
func TestTriangularDerivationNamesTheSumAndTheSimplification(t *testing.T) {
	report, _ := analyzeSource(t, triangularFixture())
	lines, ok := resultAt(t, report, triangularFixture(), triangularOuter).TriangularDerivation()
	if !ok {
		t.Fatal("the outer loop states no derivation")
	}
	sum, total := lines[0], lines[1]
	if !strings.HasPrefix(sum, "Σ(0 ≤ i < n)") || !strings.HasSuffix(sum, "= n·(n - 1)/2") {
		t.Errorf("the first equation states %q, want the sum over the outer index", sum)
	}
	if strings.Contains(sum, "match") {
		t.Errorf("the first equation sums matches, not comparisons: %q", sum)
	}
	if !strings.HasPrefix(total, "Θ(1 + n + n·(n - 1)/2)") || !strings.HasSuffix(total, "= Θ(1 + n²)") {
		t.Errorf("the second equation states %q, want the proved simplification", total)
	}
}
