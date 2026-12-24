package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestDoublingLoopsRemainUnknown guards doubling loops against unsound
// logarithmic claims: each fixture below can overflow for n = MaxInt, the input
// a Θ(log n) claim must also cover, so the honest time bound is unknown for the
// loop and its enclosing declaration, with no exact halving, trip, or cumulative
// counts.
//
// Boundary math: on a 64-bit int, MaxInt = 2^63 − 1. Starting at p = 1, each
// fixture doubles to p = 2^62, which every guard here still accepts — the
// halved guard p <= n/2+1 reads p <= 2^62 because (2^63 − 1)/2 + 1 = 2^62.
// The next doubling, p *= 2 or p <<= 1 (which wrap identically), overflows
// to MinInt = −2^63, whose guard also holds; the next wrap gives 0, where
// 0 * 2 stays 0 while every guard still holds, so the loop is stuck at 0 and
// never terminates; the fixtures are type-checked but never executed.
func TestDoublingLoopsRemainUnknown(t *testing.T) {
	cases := []struct {
		name   string
		guard  string
		update string
	}{
		{
			name:   "exclusive guard, multiplication",
			guard:  "p < n",
			update: "p *= 2",
		},
		{
			name:   "inclusive guard, multiplication",
			guard:  "p <= n",
			update: "p *= 2",
		},
		{
			name:   "exclusive guard, left shift",
			guard:  "p < n",
			update: "p <<= 1",
		},
		{
			name:   "halved inclusive guard, multiplication",
			guard:  "p <= n/2+1",
			update: "p *= 2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "package demo\n\nfunc Next(n int) int {\n\tp := 1\n\tfor " + tc.guard +
				" {\n\t\t" + tc.update + "\n\t}\n\treturn p\n}\n"
			anchor := "for " + tc.guard + " {"
			report, _ := analyzeSource(t, src)

			declaration := onlyFunction(t, report)
			loop := findResult(t, report, src, analysis.TargetStatement, anchor)
			if loop == nil {
				t.Fatalf("the loop %q carries no statement result:\n%s", anchor, dumpResults(report))
			}

			for _, target := range []struct {
				label  string
				result analysis.Result
			}{
				{"declaration", *declaration},
				{"loop", *loop},
			} {
				if target.result.Time.Supported() || target.result.Time.Kind != analysis.Unknown {
					t.Errorf("%s: bound = %s, want unknown\n  reason: %s",
						target.label, describeBound(target.result), target.result.Reason)
				}
				if target.result.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("%s: growth = %v, want no logarithmic class", target.label, target.result.Time.Growth)
				}
				if target.result.Trips != nil {
					t.Errorf("%s: carries an exact trip count %+v", target.label, *target.result.Trips)
				}
				if target.result.Halving != nil {
					t.Errorf("%s: carries an exact halving fact %+v", target.label, *target.result.Halving)
				}
				if target.result.Cumulative != nil {
					t.Errorf("%s: carries cumulative counts %+v", target.label, *target.result.Cumulative)
				}
			}

			// No result anywhere in the report may claim a logarithmic bound,
			// however the fixture is otherwise classified.
			for _, result := range report.Results {
				if result.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("the report claims a logarithmic bound at line %d: %s",
						result.Target.Range.Start.Line, result.Reason)
				}
			}
		})
	}
}
