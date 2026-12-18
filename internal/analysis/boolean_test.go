package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

const booleanFile = `package demo

type Flag bool

type Cell struct{ on, off bool }

func Both(a, b bool) bool { return a && b }
func Or(x, y bool) bool { return x || y }
func Not(p, q bool) bool { return !(p && q) }
func Nest(u, v, w bool) bool { return u || v && w }
func Typed(f1, f2 Flag) Flag { return f1 && f2 }
func Edges(c Cell) bool { return c.on && !c.off }
func RightCond(xs []int, flag bool) bool { return flag && len(xs) > 0 }
func BothSized(xs, ys []int) bool { return len(xs) > 0 && len(ys) > 0 && cap(ys) > 0 }
func OpaqueCall(flag bool) bool { return flag && External(flag) }
func DecisiveAnd(flag bool) bool { return false && External(flag) }
func DecisiveOr(flag bool) bool { return true || External(flag) }
func CompareText(s, t string, flag bool) bool { return s != t && flag }
func Text(s string, flag bool) bool { return s != "" && flag }
func Broken(flag bool) bool { return flag && 1 }

func External(b bool) bool
`

type booleanCase struct {
	anchor      string
	kind        analysis.TargetKind
	bound       string
	assumptions int
	reason      string
	decl        string
}

func TestBooleanShortCircuitTable(t *testing.T) {
	tests := []booleanCase{
		{anchor: "func Both", kind: analysis.TargetFunction, bound: establishedBound},
		{anchor: "return a && b", kind: analysis.TargetStatement, bound: establishedBound},
		{anchor: "a && b", bound: establishedBound, reason: "If it is false"},
		{anchor: "x || y", bound: establishedBound, reason: "If it is true"},
		{anchor: "p && q", bound: establishedBound, decl: "Not"},
		{anchor: "u || v && w", bound: establishedBound},
		{anchor: "f1 && f2", bound: establishedBound},
		{anchor: "c.on && !c.off", bound: establishedBound},
		{anchor: "flag && len(xs) > 0", bound: conditionalBound, assumptions: 1, decl: "RightCond"},
		{anchor: "len(xs) > 0 && len(ys) > 0 && cap(ys) > 0", bound: conditionalBound, assumptions: 2, decl: "BothSized"},
		{anchor: "flag && External(flag)", bound: boundUnknown, reason: "its callee"},
		{anchor: "false && External(flag)", bound: boundUnknown, reason: "its callee"},
		{anchor: "true || External(flag)", bound: boundUnknown, reason: "its callee"},
		{anchor: `s != "" && flag`, bound: establishedBound, reason: "If it is false"},
		{anchor: `s != t && flag`, bound: boundUnknown, reason: "s is not a resolved fixed-width scalar"},
		{anchor: "flag && 1", bound: boundUnknown, reason: "resolved boolean"},
	}
	report, _ := analyzeSource(t, booleanFile)
	for _, tt := range tests {
		t.Run(tt.anchor, func(t *testing.T) {
			kind := tt.kind
			if kind == analysis.TargetUnknown {
				kind = analysis.TargetExpression
			}
			result := findResult(t, report, booleanFile, kind, tt.anchor)
			if result == nil {
				t.Fatalf("no %v result for %q", kind, tt.anchor)
			}
			if tt.bound == boundUnknown {
				if result.Supported() {
					t.Errorf("%s is supported: %s", tt.anchor, describeBound(*result))
				}
				if !strings.Contains(result.Reason, tt.reason) {
					t.Errorf("reason %q does not contain %q", result.Reason, tt.reason)
				}
				return
			}
			if got := describeBound(*result); got != tt.bound {
				t.Errorf("bound = %s, want %s\n  reason: %s", got, tt.bound, result.Reason)
			}
			if len(result.Time.Evidence) == 0 {
				t.Error("the supported bound carries no evidence")
			}
			// A constant carries no input size in either dimension.
			if result.Time.Dimension != (analysis.Dimension{}) || result.Time.InnerDimension != (analysis.Dimension{}) {
				t.Errorf("the constant bound carries a dimension: %+v", result.Time.Dimension)
			}
			// The bound is a cost per evaluation, never a count of how many times
			// an operand runs.
			if result.Trips != nil || result.Cumulative != nil {
				t.Errorf("%s carries a count: trips=%v cumulative=%v", tt.anchor, result.Trips, result.Cumulative)
			}
			if tt.reason != "" && !strings.Contains(result.Reason, tt.reason) {
				t.Errorf("reason %q does not contain %q", result.Reason, tt.reason)
			}
			checkAssumptions(t, result.Time.Assumptions, tt.assumptions)
			if tt.decl == "" {
				return
			}
			decl := findResult(t, report, booleanFile, analysis.TargetFunction, "func "+tt.decl)
			if decl == nil {
				t.Fatalf("the declaration %s has no result", tt.decl)
			}
			if got := describeBound(*decl); got != tt.bound {
				t.Errorf("%s states %s, want %s\n  reason: %s", tt.decl, got, tt.bound, decl.Reason)
			}
			checkAssumptions(t, decl.Time.Assumptions, tt.assumptions)
		})
	}
}

// checkAssumptions asserts that a bound states exactly want preconditions and
// states each of them once, however many operands carried one.
func checkAssumptions(t *testing.T, assumptions []string, want int) {
	t.Helper()
	if len(assumptions) != want {
		t.Fatalf("%d assumptions, want %d: %v", len(assumptions), want, assumptions)
	}
	for i, assumption := range assumptions {
		if slices.Contains(assumptions[:i], assumption) {
			t.Errorf("assumption stated twice: %q", assumption)
		}
	}
}
