package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// The preconditions the two descriptor reads carry. They are restated here rather
// than shared with the rules, so a change to either wording fails a test.
const (
	// lenAssumption is how a claim over the length alone states its precondition,
	// naming no built-in because there is no other claim in the list to confuse it
	// with.
	lenAssumption = "the predeclared name is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
	// lenNamedAssumption is the same precondition as a claim that reads both fields
	// states it, naming len so the two preconditions cannot be swapped.
	lenNamedAssumption = "the predeclared len is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
	capAssumption = "the predeclared cap is not shadowed by a declaration in another file of the " +
		"same package, which this analysis cannot read"
)

// capEvidence is what a cap claim states it rests on.
var capEvidence = []string{
	"cap resolved to the predeclared built-in by the checker",
	"the capacity is one fixed-width field of the slice descriptor, read in place",
}

// decl wraps declarations in a package clause, so a fixture holds only the shapes
// the case is about.
func decl(declarations ...string) string {
	return "package demo\n\n" + strings.Join(declarations, "\n\n") + "\n"
}

// wantResult returns the result of one kind at an anchor, failing when there is none.
func wantResult(t *testing.T, report analysis.Report, src string, kind analysis.TargetKind, anchor string) analysis.Result {
	t.Helper()
	result := findResult(t, report, src, kind, anchor)
	if result == nil {
		t.Fatalf("the report holds no %v result at %q", kind, anchor)
	}
	return *result
}

// wantUnknown asserts a result claims no bound.
func wantUnknown(t *testing.T, result analysis.Result, reason string) {
	t.Helper()
	if result.Time.Supported() {
		t.Errorf("claimed as %s, want unknown:\n  %s", describeBound(result), result.Reason)
	}
	if !strings.Contains(result.Reason, reason) {
		t.Errorf("reason %q does not contain %q", result.Reason, reason)
	}
}

// TestCapReadIsOneConditionalDescriptorLoad covers the shapes the rule reads as one
// fixed descriptor load. Each is Θ(1) under the cap assumption and nothing else.
func TestCapReadIsOneConditionalDescriptorLoad(t *testing.T) {
	tests := []struct {
		name   string
		src    string
		kind   analysis.TargetKind
		anchor string
	}{
		{"parameter", decl(`func Capacity(xs []int) int { return cap(xs) }`), analysis.TargetExpression, "cap(xs)"},
		{
			"named slice type",
			decl("type Ints []int", `func Capacity(xs Ints) int { return cap(xs) }`),
			analysis.TargetExpression, "cap(xs)",
		},
		{
			"aliased slice type",
			decl("type Alias = []int", `func Capacity(xs Alias) int { return cap(xs) }`),
			analysis.TargetExpression, "cap(xs)",
		},
		{
			"declaration of the read",
			decl(`func Capacity(xs []int) int { capacity := cap(xs); return capacity }`),
			analysis.TargetStatement, "capacity := cap(xs)",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			result := wantResult(t, report, tc.src, tc.kind, tc.anchor)
			if got := describeBound(result); got != conditionalBound {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, conditionalBound, result.Reason)
			}
			if result.Time.Certainty != analysis.CertaintyConditional {
				t.Errorf("certainty = %v, want %v", result.Time.Certainty, analysis.CertaintyConditional)
			}
			if want := []string{capAssumption}; !slices.Equal(result.Time.Assumptions, want) {
				t.Errorf("assumptions = %q, want %q", result.Time.Assumptions, want)
			}
			// A statement states the declaration's own evidence around the read, so
			// only the read itself is held to the descriptor evidence.
			if tc.kind != analysis.TargetExpression {
				return
			}
			if !slices.Equal(result.Time.Evidence, capEvidence) {
				t.Errorf("evidence = %q, want %q", result.Time.Evidence, capEvidence)
			}
			if !strings.Contains(result.Reason, "cap of a slice") {
				t.Errorf("reason %q does not name the cap read", result.Reason)
			}
		})
	}
}

// TestCapReadIsRefusedElsewhere covers the invocations the rule declines, each with
// the reason that names what it could not establish.
func TestCapReadIsRefusedElsewhere(t *testing.T) {
	tests := []struct{ name, src, anchor, reason string }{
		{
			"shadowed by a function",
			decl(`func Capacity(xs []int) int { return cap(xs) }`, `func cap(xs []int) int { return len(xs) }`),
			"cap(xs)", "cap is not the predeclared built-in at this position; the name is shadowed here",
		},
		{
			"shadowed by a parameter",
			decl(`func Capacity(xs []int, cap func([]int) int) int { return cap(xs) }`),
			"cap(xs)", "cap is not the predeclared built-in at this position; the name is shadowed here",
		},
		{
			"shadowed by a local",
			decl(`func Capacity(xs []int) int { cap := func(v []int) int { return 0 }; return cap(xs) }`),
			"cap(xs)", "cap is not the predeclared built-in at this position; the name is shadowed here",
		},
		{
			"called through a function value",
			decl(`func Capacity(xs []int) int { read := func(s []int) int { return cap(s) }; return read(xs) }`),
			"read(xs)", "call to read is not a supported operation",
		},
		{
			// A one-return field getter is a forward target now, so the callee
			// here holds three statements and is no getter: the caller earns no
			// claim either way.
			"method call",
			decl("type counter struct{ n int }",
				`func (c counter) Get() int { total := c.n; total = total + 1; return total }`,
				`func Capacity(c counter) int { return c.Get() }`),
			"c.Get()", "call through Get is not resolved to a supported operation",
		},
		{
			"type parameter",
			decl(`func Capacity[T any](xs T) int { return cap(xs) }`),
			"cap(xs)", "cap is applied to xs, which is not a slice",
		},
		{
			"unresolved import type",
			decl(`import "strings"`, `func Capacity(xs strings.Reader) int { return cap(xs) }`),
			"cap(xs)", "cap is applied to xs, which is not a slice",
		},
		{
			"expensive argument",
			decl(`func External(n int) int`, `func Capacity(xs []int) int { return cap(xs[0:External(1)]) }`),
			"cap(xs[0:External(1)])", "cap cannot be classified because its operand cannot",
		},
		{
			"too many arguments",
			decl(`func Capacity(xs []int) int { return cap(xs, xs) }`),
			"cap(xs, xs)", "cap is called with the wrong number of arguments",
		},
		{"no argument", decl(`func Capacity() int { return cap() }`), "cap()",
			"cap is called with the wrong number of arguments"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			wantUnknown(t, wantResult(t, report, tc.src, analysis.TargetExpression, tc.anchor), tc.reason)
		})
	}
}

// A declared type called cap gives a conversion without a built-in assumption.
func TestTypeNamedCapIsAConversion(t *testing.T) {
	src := decl("type cap int", `func Width(v int) cap { return cap(v) }`)
	report, _ := analyzeSource(t, src)
	result := wantResult(t, report, src, analysis.TargetExpression, "cap(v)")
	if got := describeBound(result); got != establishedBound {
		t.Errorf("bound = %s, want %s\n  reason: %s", got, establishedBound, result.Reason)
	}
	if strings.Contains(result.Reason, "shadowed") {
		t.Errorf("the reason calls a type a shadowed built-in: %s", result.Reason)
	}
	if len(result.Time.Assumptions) != 0 {
		t.Errorf("assumptions = %v, want none", result.Time.Assumptions)
	}
}

// TestCapOverTypesGoAllowsButTheModelDoesNot covers the operands cap is valid Go
// over and the rule does not read, an array, a pointer to one and a channel. The
// checker reports no problem in any of them, and each still earns no claim.
func TestCapOverTypesGoAllowsButTheModelDoesNot(t *testing.T) {
	tests := []struct{ name, src, anchor string }{
		{"array", decl(`func Capacity(arr [4]int) int { return cap(arr) }`), "cap(arr)"},
		{"pointer to array", decl(`func Capacity(arr *[4]int) int { return cap(arr) }`), "cap(arr)"},
		{"channel", decl(`func Capacity(ch chan int) int { return cap(ch) }`), "cap(ch)"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if report.IllTyped {
				t.Errorf("the checker reports %q, want no problem in valid Go", report.TypeErrors)
			}
			result := wantResult(t, report, tc.src, analysis.TargetExpression, tc.anchor)
			wantUnknown(t, result, "is not a slice; its capacity is not a descriptor load")
		})
	}
}

// TestCapOverIllTypedOperands covers the operands cap is not valid Go over, a string
// and a map. The checker refuses them too, which is what reports the file ill typed.
func TestCapOverIllTypedOperands(t *testing.T) {
	tests := []struct{ name, src, anchor, operand string }{
		{"string", decl(`func Capacity(s string) int { return cap(s) }`), "cap(s)", "s"},
		{"map", decl(`func Capacity(m map[string]int) int { return cap(m) }`), "cap(m)", "m"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tc.src)
			if !report.IllTyped {
				t.Error("the checker reports no problem, want one")
			}
			if len(report.TypeErrors) != 1 {
				t.Errorf("type errors = %q, want exactly one", report.TypeErrors)
			}
			result := wantResult(t, report, tc.src, analysis.TargetExpression, tc.anchor)
			wantUnknown(t, result, "cap is applied to "+tc.operand+", which is not a slice")
		})
	}
}

// Neither len nor cap accepts an ellipsis.
func TestMalformedInvocationIsNeverAClaim(t *testing.T) {
	src := decl(
		`func Length(xs []int) int { return len(xs...) }`,
		`func Capacity(xs []int) int { return cap(xs...) }`,
	)
	report, _ := analyzeSource(t, src)
	for _, tc := range []struct{ anchor, name string }{
		{"len(xs...)", "len"}, {"cap(xs...)", "cap"},
	} {
		result := wantResult(t, report, src, analysis.TargetExpression, tc.anchor)
		wantUnknown(t, result, tc.name+" is called with an ellipsis")
	}
}

// TestLenReadAloneKeepsItsOwnWording covers the length read beside the capacity
// read, which keeps the one evidence entry and the unnamed assumption it has always
// carried.
func TestLenReadAloneKeepsItsOwnWording(t *testing.T) {
	src := decl(`func Length(xs []int) int { return len(xs) }`)
	report, _ := analyzeSource(t, src)
	result := wantResult(t, report, src, analysis.TargetExpression, "len(xs)")

	want := []string{"len resolved to the predeclared built-in by the checker"}
	if !slices.Equal(result.Time.Evidence, want) {
		t.Errorf("len evidence = %q, want %q", result.Time.Evidence, want)
	}
	if alone := []string{lenAssumption}; !slices.Equal(result.Time.Assumptions, alone) {
		t.Errorf("len assumptions = %q, want %q", result.Time.Assumptions, alone)
	}
}

// TestCapAndLenStateBothAssumptionsByName covers one target that reads both fields.
// The two claims rest on different names, so a combined claim states both, each once
// and by name, in the order its operands appear.
func TestCapAndLenStateBothAssumptionsByName(t *testing.T) {
	src := decl(
		`func Both(xs []int) int { return len(xs) + cap(xs) }`,
		`func Reversed(xs []int) int { return cap(xs) + len(xs) }`,
		`func Repeated(xs []int) int { return cap(xs) + len(xs) + len(xs) }`,
		`func Separate(xs []int) int { capacity := cap(xs); length := len(xs); return capacity + length }`,
	)
	report, _ := analyzeSource(t, src)

	for _, tc := range []struct {
		kind   analysis.TargetKind
		anchor string
		want   []string
	}{
		{analysis.TargetExpression, "len(xs) + cap(xs)", []string{lenNamedAssumption, capAssumption}},
		{analysis.TargetExpression, "cap(xs) + len(xs)", []string{capAssumption, lenNamedAssumption}},
		{analysis.TargetExpression, "cap(xs) + len(xs) + len(xs)", []string{capAssumption, lenNamedAssumption}},
		{analysis.TargetFunction, "func Both", []string{lenNamedAssumption, capAssumption}},
		{analysis.TargetFunction, "func Reversed", []string{capAssumption, lenNamedAssumption}},
		{analysis.TargetFunction, "func Separate", []string{capAssumption, lenNamedAssumption}},
	} {
		t.Run(tc.anchor, func(t *testing.T) {
			result := wantResult(t, report, src, tc.kind, tc.anchor)
			if !slices.Equal(result.Time.Assumptions, tc.want) {
				t.Errorf("%s assumptions = %q, want %q", tc.anchor, result.Time.Assumptions, tc.want)
			}
		})
	}

	// Two reads in separate statements keep one precondition each.
	for _, tc := range []struct{ anchor, want string }{
		{"capacity := cap(xs)", capAssumption},
		{"length := len(xs)", lenAssumption},
	} {
		result := wantResult(t, report, src, analysis.TargetStatement, tc.anchor)
		if want := []string{tc.want}; !slices.Equal(result.Time.Assumptions, want) {
			t.Errorf("%s assumptions = %q, want %q", tc.anchor, result.Time.Assumptions, want)
		}
	}
}

// capGuardFixture is the indexed product with its outer guard read from the capacity
// instead of the length.
const capGuardFixture = `package demo

func Products(a, b []int) int {
	total := 0
	for i := 0; i < cap(a); i++ {
		for j := 0; j < len(b); j++ {
			total += a[i] * b[j]
		}
	}
	return total
}
`

// TestCapGuardEarnsNoCountOrProof covers a cap in a loop guard. Only a length bounds
// a traversal, so the loop states no count and no growing bound.
func TestCapGuardEarnsNoCountOrProof(t *testing.T) {
	report, _ := analyzeSource(t, capGuardFixture)
	declaration := wantResult(t, report, capGuardFixture, analysis.TargetFunction, "func Products")
	wantUnknown(t, declaration, "Products is not a supported constant-time function")

	for i := range report.Results {
		result := &report.Results[i]
		if result.Trips != nil || result.Halving != nil || result.Indexed != nil || result.NestedRanges != nil {
			t.Errorf("the result at line %d carries a count the cap guard did not earn", result.Target.Range.Start.Line)
		}
		if result.Time.Growth == analysis.GrowthLinear || result.Time.Growth == analysis.GrowthNestedRanges {
			t.Errorf("the result at line %d claims Θ(%s), which a capacity does not prove",
				result.Target.Range.Start.Line, result.Time.Expression)
		}
	}
}

// TestCapSurvivesInsideAnUnsupportedParent covers a supported cap read beside a call
// the rules cannot cost. The parent stays unknown and the read keeps its claim.
func TestCapSurvivesInsideAnUnsupportedParent(t *testing.T) {
	src := decl(
		`func External(n int) int`,
		`func Mixed(xs []int) int { return External(1) + cap(xs) }`,
	)
	report, _ := analyzeSource(t, src)

	wantUnknown(t, wantResult(t, report, src, analysis.TargetExpression, "External(1) + cap(xs)"),
		"call to External is not a supported operation")
	capacity := wantResult(t, report, src, analysis.TargetExpression, "cap(xs)")
	if got := describeBound(capacity); got != conditionalBound {
		t.Errorf("cap bound = %s, want %s", got, conditionalBound)
	}
}
