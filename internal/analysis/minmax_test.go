package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// The preconditions the two selection built-ins carry. They are restated here
// rather than shared with the rules, so a change to either wording fails a test.
const (
	minAssumption = "the predeclared min is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
	maxAssumption = "the predeclared max is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
	packageMinAssumption = "no file outside the checked set shadows the predeclared min"
	packageMaxAssumption = "no file outside the checked set shadows the predeclared max"
)

// minEvidence is what a two-operand min claim states it rests on.
var minEvidence = []string{
	"min resolved to the predeclared built-in by the checker",
	"the source fixes the operand count at 2, and every operand is evaluated with fixed cost",
	"the comparisons that select among the operands are ordered comparisons of fixed-width numeric values",
}

// TestMinMaxIsOneConditionalSelection covers the shapes the rule reads as one
// conditional selection: the call itself, a statement holding it and the
// declaration enclosing it. Each is Θ(1) under the min assumption and nothing
// else.
func TestMinMaxIsOneConditionalSelection(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		kind   analysis.TargetKind
		anchor string
	}{
		{"call", decl(`func Smallest(a, b int) int { return min(a, b) }`), analysis.TargetExpression, "min(a, b)"},
		{
			"statement",
			decl(`func Smallest(a, b int) int { smallest := min(a, b); return smallest }`),
			analysis.TargetStatement, "smallest := min(a, b)",
		},
		{
			"enclosing declaration",
			decl(`func Smallest(a, b int) int { return min(a, b) }`),
			analysis.TargetFunction, "func Smallest",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
			}
			result := wantResult(t, report, tc.src, tc.kind, tc.anchor)
			if got := describeBound(result); got != conditionalBound {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if result.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("certainty = %v, want %v", result.Time.Certainty, analysis.CertaintyConditional)
			}
			if want := []string{minAssumption}; !slices.Equal(result.Time.Assumptions, want) {
				t.Errorf("assumptions = %q, want %q", result.Time.Assumptions, want)
			}
			// A statement states the declaration's own evidence around the call, so
			// only the call itself is held to the selection evidence.
			if tc.kind != analysis.TargetExpression {
				return
			}
			if !slices.Equal(result.Time.Evidence, minEvidence) {
				t.Errorf("evidence = %q, want %q", result.Time.Evidence, minEvidence)
			}
			if !strings.Contains(result.Reason, "min of fixed-width numeric operands") {
				t.Errorf("reason %q does not name the selection", result.Reason)
			}
		})
	}
}

// TestMinMaxOverNumericShapes covers the operand shapes the rule reads: named
// types, aliases, floats, untyped constants, a single operand and max. Each is
// valid Go and each earns the one conditional bound.
func TestMinMaxOverNumericShapes(t *testing.T) {
	tests := []struct {
		name       string
		src        string
		anchor     string
		assumption string
	}{
		{"named type", decl("type Count int32", `func Smallest(a, b Count) Count { return min(a, b) }`),
			"min(a, b)", minAssumption},
		{"aliased type", decl("type Alias = float64", `func Smaller(a, b Alias) float64 { return min(a, b) }`),
			"min(a, b)", minAssumption},
		{"floats", decl(`func Smaller(a, b float64) float64 { return min(a, b) }`), "min(a, b)", minAssumption},
		{"float with untyped constant", decl(`func Smaller(a float64) float64 { return min(a, 1.0) }`),
			"min(a, 1.0)", minAssumption},
		{"untyped constants", decl(`func Pick() int { return min(3, 7) }`), "min(3, 7)", minAssumption},
		{"one operand", decl(`func Smallest(a int) int { return min(a) }`), "min(a)", minAssumption},
		{"max", decl(`func Largest(a, b int) int { return max(a, b) }`), "max(a, b)", maxAssumption},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
			}
			result := wantResult(t, report, tc.src, analysis.TargetExpression, tc.anchor)
			if got := describeBound(result); got != conditionalBound {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if want := []string{tc.assumption}; !slices.Equal(result.Time.Assumptions, want) {
				t.Errorf("assumptions = %q, want %q", result.Time.Assumptions, want)
			}
		})
	}
}

// TestMinMaxAssumptionsPropagateDeduplicateAndOrder covers what nested calls
// carry up: every operand assumption rides into the call, duplicates collapse,
// first-use order is kept, and len is named whenever it shares a list with a
// min or max precondition, while len alone keeps the wording it has always
// carried.
func TestMinMaxAssumptionsPropagateDeduplicateAndOrder(t *testing.T) {
	src := decl(
		`func Nested(a, b, c int) int { return min(a, min(b, c)) }`,
		`func Mixed(a []int, b, c int) int { return min(len(a), max(b, c)) }`,
		`func Clamp(n, lo, hi int) int { return max(lo, min(n, hi)) }`,
		`func Alone(a []int) int { return len(a) }`,
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
	}

	for _, tc := range []struct {
		kind   analysis.TargetKind
		anchor string
		want   []string
	}{
		{analysis.TargetFunction, "func Nested", []string{minAssumption}},
		{analysis.TargetFunction, "func Mixed", []string{lenNamedAssumption, maxAssumption, minAssumption}},
		{analysis.TargetFunction, "func Clamp", []string{minAssumption, maxAssumption}},
		{analysis.TargetFunction, "func Alone", []string{lenAssumption}},
		{analysis.TargetExpression, "min(len(a), max(b, c))", []string{lenNamedAssumption, maxAssumption, minAssumption}},
		{analysis.TargetExpression, "max(lo, min(n, hi))", []string{minAssumption, maxAssumption}},
		{analysis.TargetExpression, "min(n, hi)", []string{minAssumption}},
	} {
		t.Run(tc.anchor, func(t *testing.T) {
			result := wantResult(t, report, src, tc.kind, tc.anchor)
			if !slices.Equal(result.Time.Assumptions, tc.want) {
				t.Errorf("%s assumptions = %q, want %q", tc.anchor, result.Time.Assumptions, tc.want)
			}
		})
	}
}

// TestMinMaxRefusesStrings covers the operands the model does not read: string
// values and string constants. The refusal names the operand and the
// integer-or-float requirement, and no literal text appears in the reason.
func TestMinMaxRefusesStrings(t *testing.T) {
	tests := []struct{ name, src, anchor string }{
		{"string operands", decl(`func Pick(s, t string) string { return min(s, t) }`), "min(s, t)"},
		{"string constants", decl(`func Pick() string { return min("a", "b") }`), `min("a", "b")`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			result := wantResult(t, report, tc.src, analysis.TargetExpression, tc.anchor)
			wantUnknown(t, result, "which is not a resolved integer or floating-point operand")
			if strings.Contains(result.Reason, `"a"`) || strings.Contains(result.Reason, "alpha") {
				t.Errorf("the reason leaks literal text: %s", result.Reason)
			}
		})
	}
}

// TestMinMaxRefusesHiddenWork covers an operand whose cost the rules cannot
// bound: a call the analyzer will not cost. The selection claims nothing and
// names the uncostable operand, and the enclosing declaration inherits the
// refusal.
//
// The helper is generic on purpose. A plain range-sum helper over the caller's own
// slice is proved now, so it no longer stands for an uncostable operand; the
// built-in still refuses it, and TestMinMaxRefusesAGrowingOperand covers that
// nearer miss beside this one.
func TestMinMaxRefusesHiddenWork(t *testing.T) {
	src := decl(
		`func Total[T int](xs []T) T {
	total := T(0)
	for _, x := range xs {
		total += x
	}
	return total
}`,
		`func Pick(xs []int) int { return min(Total(xs), 1) }`,
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
	}

	selection := wantResult(t, report, src, analysis.TargetExpression, "min(Total(xs), 1)")
	wantUnknown(t, selection, "min cannot be classified because operand 1 cannot")
	if !strings.Contains(selection.Reason, "the call to Total is not a supported operation") {
		t.Errorf("reason %q does not name the uncostable operand", selection.Reason)
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func Pick")
	wantUnknown(t, declaration, "Pick is not a supported constant-time function")
}

// TestMinMaxRefusesAGrowingOperand is the adjacent premise of the one above: a
// proved scan over the caller's own slice is a costable operand now, and the
// built-in still refuses it. The selection claims nothing, the operand keeps the
// linear bound it earned on its own, and the enclosing declaration inherits the
// refusal rather than the operand's growth.
func TestMinMaxRefusesAGrowingOperand(t *testing.T) {
	src := decl(
		`func Total(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}`,
		`func Pick(xs []int) int { return min(Total(xs), 1) }`,
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
	}
	operand := wantResult(t, report, src, analysis.TargetExpression, "Total(xs)")
	if got := describeBound(operand); got != "Θ(1 + n)/established" {
		t.Errorf("Total(xs) is %s, want Θ(1 + n)/established\n  reason: %s", got, operand.Reason)
	}
	selection := wantResult(t, report, src, analysis.TargetExpression, "min(Total(xs), 1)")
	wantUnknown(t, selection, "min cannot be classified because operand 1 cannot")
	if !strings.Contains(selection.Reason, "grows with an input size") {
		t.Errorf("reason %q does not say why operand 1 cannot carry the call", selection.Reason)
	}
	declaration := wantResult(t, report, src, analysis.TargetFunction, "func Pick")
	wantUnknown(t, declaration, "Pick is not a supported constant-time function")
}

// TestMinMaxShadowingKeepsOrdinaryDispatch covers the valid shadowings. A
// function or a parameter named min keeps the ordinary leaf and callee
// dispatch, a type named min keeps the conversion rule, and none of them earns
// a built-in claim.
func TestMinMaxShadowingKeepsOrdinaryDispatch(t *testing.T) {
	t.Run("function", func(t *testing.T) {
		src := decl(
			`func min(a, b int) int { return a + b }`,
			`func Use(a, b int) int { return min(a, b) }`,
		)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
		}
		call := wantResult(t, report, src, analysis.TargetExpression, "min(a, b)")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
		}
		if len(call.Time.Assumptions) != 0 {
			t.Errorf("assumptions = %q, want none", call.Time.Assumptions)
		}
		if !strings.Contains(call.Reason, "scalar leaf") {
			t.Errorf("reason %q does not name the leaf rule", call.Reason)
		}
		if strings.Contains(call.Reason, "built-in") || strings.Contains(call.Reason, "shadowed") {
			t.Errorf("the reason calls an ordinary function a built-in: %s", call.Reason)
		}
	})

	t.Run("parameter", func(t *testing.T) {
		src := decl(`func Use(a, b int, min func(int, int) int) int { return min(a, b) }`)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
		}
		wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, "min(a, b)"),
			"the cost of a call belongs to its callee")
	})

	t.Run("type", func(t *testing.T) {
		src := decl("type min int", `func Use(x int) min { return min(x) }`)
		report, _ := analyzeSource(t, src)
		if report.IllTyped {
			t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
		}
		call := wantResult(t, report, src, analysis.TargetExpression, "min(x)")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
		}
		if len(call.Time.Assumptions) != 0 {
			t.Errorf("assumptions = %q, want none", call.Time.Assumptions)
		}
		if strings.Contains(call.Reason, "shadowed") {
			t.Errorf("the reason calls a type a shadowed built-in: %s", call.Reason)
		}
	})
}

// TestMinMaxPackageScope covers the package restatement of both preconditions,
// the shadowing a sibling file makes visible to the checker, and the isolated
// wording the single-file report keeps.
func TestMinMaxPackageScope(t *testing.T) {
	const selection = "package demo\nfunc Smallest(a, b []int) int { return min(len(a), len(b)) }\n"
	const clamp = "package demo\nfunc Clamp(n, lo, hi int) int { return max(lo, min(n, hi)) }\n"

	t.Run("restatement", func(t *testing.T) {
		report := withSibling(t, selection)
		if report.IllTyped {
			t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
		}
		for _, tc := range []struct {
			kind   analysis.TargetKind
			anchor string
			want   []string
		}{
			{analysis.TargetExpression, "min(len(a), len(b))", []string{packageLength, packageMinAssumption}},
			{analysis.TargetFunction, "func Smallest", []string{packageLength, packageMinAssumption}},
		} {
			got := wantResult(t, report, selection, tc.kind, tc.anchor)
			if !slices.Equal(got.Time.Assumptions, tc.want) {
				t.Errorf("%s assumptions = %q, want %q", tc.anchor, got.Time.Assumptions, tc.want)
			}
		}
		clamped := withSibling(t, clamp)
		if clamped.IllTyped {
			t.Errorf("the checker reports %q, want no problem in valid Go", clamped.TypeErrors)
		}
		declaration := wantResult(t, clamped, clamp, analysis.TargetFunction, "func Clamp")
		if want := []string{packageMinAssumption, packageMaxAssumption}; !slices.Equal(declaration.Time.Assumptions, want) {
			t.Errorf("func Clamp assumptions = %q, want %q", declaration.Time.Assumptions, want)
		}
	})

	t.Run("sibling shadow", func(t *testing.T) {
		const use = "func Use(a, b int) int { return min(a, b) }"
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("use.go", use),
			packageInput("shadow.go", "func min(a, b int) int { return a + b }"),
		})
		reports := packageReports(t, files, set)
		if reports[0].IllTyped {
			t.Errorf("the checker reports %q, want no problem in valid Go", reports[0].TypeErrors)
		}
		call := wantResult(t, reports[0], "package p\n"+use+"\n", analysis.TargetExpression, "min(a, b)")
		if got := describeBound(call); got != establishedBound {
			t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, call.Reason)
		}
		if len(call.Time.Assumptions) != 0 {
			t.Errorf("assumptions = %q, want none", call.Time.Assumptions)
		}
	})

	t.Run("isolated wording", func(t *testing.T) {
		const src = "package demo\nfunc Smallest(a, b int) int { return min(a, b) }"
		report, _ := analyzeSource(t, src)
		call := wantResult(t, report, src, analysis.TargetExpression, "min(a, b)")
		if len(call.Time.Assumptions) != 1 || !strings.Contains(call.Time.Assumptions[0], "another file of the same package") {
			t.Errorf("changed isolated scope: %q", call.Time.Assumptions)
		}
	})
}

// TestMinMaxMalformedInvocations covers the invocations the rule refuses before
// any operand is read: no argument at all and an ellipsis spread. Both are
// invalid Go, so the report carries the checker's diagnostics as well.
func TestMinMaxMalformedInvocations(t *testing.T) {
	src := decl(
		`func Broken() int { return min() }`,
		`func Spread(xs []int) int { return min(xs...) }`,
	)
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Error("the checker reports no problem, want one")
	}
	if len(report.TypeErrors) == 0 {
		t.Error("missing diagnostics for the invalid invocations")
	}

	for _, tc := range []struct{ anchor, reason string }{
		{"min()", "min is called with no argument"},
		{"min(xs...)", "min is called with an ellipsis"},
	} {
		wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, tc.anchor), tc.reason)
	}
}
