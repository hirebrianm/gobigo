package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestGuardedScalarResultGroups covers the guard rule over a fixed number of
// explicit unnamed fixed-width scalar results, applied uniformly to guards,
// else and else-if arms, short declarations and initializers, and the receivers
// the rule already admits. The single string result keeps its own exception.
func TestGuardedScalarResultGroups(t *testing.T) {
	for _, tc := range []struct {
		name, function, src, want string
		assumptions               int
	}{
		{"pair over a slice", "First", decl(
			`func First(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return xs[0], true }`,
		), conditionalBound, 1},
		{"established pair", "Positive", decl(
			`func Positive(x int) (int, bool) { if x <= 0 { return 0, false }; return x, true }`,
		), establishedBound, 0},
		{"triple", "Split", decl(
			`func Split(x int) (int, int, int) { if x < 0 { return 0, 0, 0 }; return x, x, x }`,
		), establishedBound, 0},
		{"assumptions in separate result positions", "Two", decl(
			`func Two(xs, ys []int) (int, int, bool) { if len(xs) == 0 { return 0, 0, false }; return len(ys), cap(ys), true }`,
		), conditionalBound, 2},
		{"scalar receiver", "Pick", decl(
			"type Rank int",
			`func (r Rank) Pick() (int, bool) { if r < 0 { return 0, false }; return 1, true }`,
		), establishedBound, 0},
		{"nil-guarded pointer receiver", "Label", decl(
			"type Row struct{ Count int }",
			`func (r *Row) Label() (int, bool) { if r == nil { return 0, false }; return r.Count, true }`,
		), conditionalBound, 1},
		{"else arm", "Either", decl(
			`func Either(x int) (int, bool) { if x < 0 { return 0, false } else { return x, true } }`,
		), establishedBound, 0},
		{"else if chain", "Chain", decl(
			`func Chain(x int) (int, bool) { if x < 0 { return -1, false } else if x == 0 { return 0, true } else { return x, true } }`,
		), establishedBound, 0},
		{"prefix and initializer", "Sized", decl(
			`func Sized(xs []int) (int, bool) { n := len(xs); if k := cap(xs); k > n { return k, true }; return 0, false }`,
		), conditionalBound, 2},
		{"string exception", "OrDefault", decl(
			`func OrDefault(s string) string { if s == "" { return "none" }; return s }`,
		), establishedBound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("unexpected type errors: %v", report.TypeErrors)
			}
			result := checkGuardResult(t, report, tc.function, tc.want, tc.assumptions)
			if len(result.Time.Evidence) == 0 {
				t.Error("a supported bound carries no evidence")
			}
			if result.Space != nil {
				t.Error("unexpected space measure")
			}
		})
	}
}

// TestGuardedScalarResultGroupsRefusals covers the well-typed shapes the rule
// turns away: a return handing back one expression that stands for the whole
// pair, a named result, an unsupported result type in any position, a call of
// unknown cost in a return, and a declaration with no results at all.
func TestGuardedScalarResultGroupsRefusals(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"implicit tuple at the final return", "Fold", decl(
			"func split(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return xs[0], true }",
			`func Fold(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return split(xs) }`,
		)},
		{"implicit tuple in a guard arm", "FoldArm", decl(
			"func pair(x int) (int, bool) { return x, true }",
			`func FoldArm(x int) (int, bool) { if x < 0 { return pair(x) }; return 0, false }`,
		)},
		{"implicit tuple in an else arm", "FoldElse", decl(
			"func pair(x int) (int, bool) { return x, true }",
			`func FoldElse(x int) (int, bool) { if x < 0 { return 0, false } else { return pair(x) } }`,
		)},
		{"named results", "Named", decl(
			`func Named(x int) (v int, ok bool) { if x < 0 { return 0, false }; return x, true }`,
		)},
		{"string among scalars", "Mixed", decl(
			`func Mixed(x int) (int, string) { if x < 0 { return 0, "zero" }; return x, "many" }`,
		)},
		{"slice among scalars", "Late", decl(
			`func Late(x int) (int, []int) { if x < 0 { return 0, nil }; return x, nil }`,
		)},
		{"unknown call in a return", "Opaq", decl(
			"var work func(int) bool",
			`func Opaq(x int) (int, bool) { if x < 0 { return 0, false }; return x, work(x) }`,
		)},
		{"unknown first arm", "Fail", decl(
			"var work func() int",
			`func Fail(x int) (int, int) { if x < 0 { return work(), x }; return 1, x }`,
		)},
		{"unknown middle position in else", "Miss", decl(
			"var work func() int",
			`func Miss(x int) (int, int, bool) { if x < 0 { return 0, x, false } else { return x, work(), true } }`,
		)},
		{"variadic parameters", "Rest", decl(
			`func Rest(x int, args ...int) (int, bool) { if x < 0 { return 0, false }; return x, true }`,
		)},
		{"generic function", "Typed", decl(
			`func Typed[T any](x int) (int, bool) { if x < 0 { return 0, false }; return x, true }`,
		)},
		{"no results", "Bare", decl(
			`func Bare(x int) { if x < 0 { return }; return }`,
		)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Fatalf("fixture should be well typed, but is not: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s\n  reason: %s",
					tc.function, got, boundUnknown, result.Reason)
			}
		})
	}
}

// TestGuardedScalarResultsIllTyped isolates the malformed inputs: a return
// whose results do not match the declared types or count. The type error, not
// the rule, is the first thing found.
func TestGuardedScalarResultsIllTyped(t *testing.T) {
	for _, tc := range []struct{ name, function, src string }{
		{"a result of the wrong kind", "Bad", decl(
			`func Bad(x int) (int, bool) { if x < 0 { return 0, "no" }; return x, true }`)},
		{"one result where two are declared", "Short", decl(
			`func Short(x int) (int, bool) { if x < 0 { return 0 }; return x, true }`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped || len(report.TypeErrors) == 0 {
				t.Fatalf("the fixture should be ill typed, but is not: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tc.function)
			if got := describeBound(result); got != boundUnknown {
				t.Errorf("%s reports %s, want %s", tc.function, got, boundUnknown)
			}
		})
	}
}

// TestGuardedScalarResultGroupsKeepScope holds the line the result shape must
// not move: the guard of a multi-result function stays unknown in isolation.
func TestGuardedScalarResultGroupsKeepScope(t *testing.T) {
	src := decl(`func First(xs []int) (int, bool) { if len(xs) == 0 { return 0, false }; return xs[0], true }`)
	report, _ := analyzeSource(t, src)
	if got := describeBound(declarationOf(t, report, "First")); got != conditionalBound {
		t.Fatalf("the declaration reports %s, want %s", got, conditionalBound)
	}
	branch := findResult(t, report, src, analysis.TargetStatement, "if len(xs)")
	if branch == nil {
		t.Fatal("no statement result for the guard of First")
	}
	if got := describeBound(*branch); got != boundUnknown {
		t.Errorf("the if statement reports %s, want it to stay unknown", got)
	}
}
