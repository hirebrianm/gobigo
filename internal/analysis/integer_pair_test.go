package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

func TestIntegerPair(t *testing.T) {
	const header = `package demo

var pair int
const Max = 4
func twice(value int) int { return value }
`
	for _, tt := range []struct {
		name, limit, body, want string
	}{
		{"Sum", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v }; return v", traversalBound},
		{"Subtract", "n", "u, v := 5, 2; for i := 0; i < n; i++ { u, v = v, u-v }; return u", traversalBound},
		{"Product", "n", "u, v := 1, 2; for range n { u, v = v, u*v }; return v", traversalBound},
		{"Reassigned", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = u, v }; return u", traversalBound},
		{"Renamed", "count", "first, second := 2, 3; for step := 0; step < count; step++ { first, second = second, first+second }; return second", traversalBound},
		{"OwnsN", "N", "u, v := 2, 3; for i := 0; i < N; i++ { u, v = v, u+v }; return v", occupiedBound},
		{"BothSides", "n", "u, v := 2, 3; for range n { u, v = u*v, v-v }; return u", traversalBound},

		{"InitNotLiteral", "n", "u, v := 2, n; for i := 0; i < n; i++ { u, v = v, u+v }; return v", boundUnknown},
		{"InitBlank", "n", "u, _ := 2, 3; for i := 0; i < n; i++ { u, u = u, u }; return u", boundUnknown},
		{"InitThree", "n", "u, v, w := 2, 3, 4; for i := 0; i < n; i++ { u, v, w = v, u+v, u*w }; return v", boundUnknown},
		{"InitParameter", "n", "n, v := 2, 3; for i := 0; i < n; i++ { n, v = v, n+v }; return v", boundUnknown},
		{"ShadowedLimit", "n", "limit := n; u, v := 2, 3; for i := 0; i < limit; i++ { u, v = v, u+v }; return v", boundUnknown},
		{"ReadsGlobal", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+pair }; return v", boundUnknown},
		{"ReadsIndex", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+i }; return v", boundUnknown},
		{"ReadsParameter", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+n }; return v", boundUnknown},
		{"Calls", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+twice(u) }; return v", boundUnknown},
		{"Nested", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v+v }; return v", boundUnknown},
		{"Divides", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u/v }; return v", boundUnknown},
		{"Shifts", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u<<v }; return v", boundUnknown},
		{"TwoStatements", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v; u++ }; return v", boundUnknown},
		// Go also rejects the unused variables declared inside this loop.
		{"ShortDeclares", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v := v, u+v }; return v", boundUnknown},
		{"ReorderedTargets", "n", "u, v := 2, 3; for i := 0; i < n; i++ { v, u = v, u+v }; return u", boundUnknown},
		{"StartedIndex", "n", "u, v := 2, 3; for i := 1; i < n; i++ { u, v = v, u+v }; return v", boundUnknown},
		{"InclusiveLimit", "n", "u, v := 2, 3; for i := 0; i <= n; i++ { u, v = v, u+v }; return v", boundUnknown},
		// A fixed named limit states dimensionless constant time, not a traversal
		// bound: the count does not depend on the parameter.
		{"FixedLimit", "n", "u, v := 2, 3; for i := 0; i < Max; i++ { u, v = v, u+v }; return v", establishedBound},
		{"OtherLimit", "n", "u, v := 2, 3; for i := 0; i < pair; i++ { u, v = v, u+v }; return v", boundUnknown},
		{"ResultSum", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v }; return u + v", boundUnknown},
		{"ResultParameter", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v }; return n", boundUnknown},
		{"ResultPair", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v }; return u, v", boundUnknown},
		{"ResultLiteral", "n", "u, v := 2, 3; for i := 0; i < n; i++ { u, v = v, u+v }; return 0", boundUnknown},
		{"InvalidFirst", "n", "u, v := 2, 3; for range n { u, v = pair, u+v }; return u", boundUnknown},
		{"GlobalOperand", "n", "u, v := 2, 3; for range n { u, v = v, pair+u }; return v", boundUnknown},
		{"NestedFirst", "n", "u, v := 2, 3; for range n { u, v = u*v+v, u }; return v", boundUnknown},
		{"WrongFirst", "n", "u, v := 2, 3; for range n { pair, v = v, u+v }; return v", boundUnknown},
		{"WrongSecond", "n", "u, v := 2, 3; for range n { u, pair = v, u+v }; return v", boundUnknown},
		{"SecondParameter", "n", "u, n := 2, 3; for range n { u, n = n, u+n }; return u", boundUnknown},
		{"RuneLiteral", "n", "u, v := 2, 'a'; for range n { u, v = u, v }; return u", boundUnknown},
		{"ParameterLimit", "n", "u, v := 2, 3; for range u { u, v = v, u+v }; return v", boundUnknown},
		{"ShadowedIndex", "n", "u, v := 2, 3; for u := 0; u < n; u++ { u, v = v, u+v }; return u", boundUnknown},
		{"MixedLiteral", "n", "u, v := 2, Max; for range n { u, v = v, u+v }; return u", boundUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := header + "func Advance(" + tt.limit + " int) int { " + tt.body + " }"
			report, _ := analyzeSource(t, src)
			fn := findResult(t, report, src, analysis.TargetFunction, "func Advance")
			loop := findResult(t, report, src, analysis.TargetStatement, "for ")
			if fn == nil || loop == nil {
				t.Fatal("missing function or loop")
			}
			if tt.name == "FixedLimit" {
				// A fixed named limit is distinct from the integer-parameter rule:
				// the fixture is valid Go, and the declaration and the loop state an
				// established dimensionless constant time with evidence and no
				// assumptions, and no storage, iteration or other fact.
				if report.IllTyped {
					t.Fatalf("the fixed-limit fixture does not type-check: %v", report.TypeErrors)
				}
				for _, result := range []*analysis.Result{fn, loop} {
					if got := describeBound(*result); got != tt.want {
						t.Errorf("%v: got %s, want %s (%s)", result.Kind, got, tt.want, result.Reason)
					}
					if bound := result.Time; bound.Expression != "1" ||
						bound.Certainty != analysis.CertaintyEstablished ||
						bound.Dimension != (analysis.Dimension{}) ||
						len(bound.Assumptions) > 0 || len(bound.Evidence) == 0 ||
						carriesAForeignFact(*result) {
						t.Errorf("%v: expected only unconditional dimensionless time, got %+v",
							result.Kind, result)
					}
				}
				if !strings.Contains(loop.Reason, "fixed limit") {
					t.Errorf("unexpected reason %q", loop.Reason)
				}
				return
			}
			for _, result := range []*analysis.Result{fn, loop} {
				if got := describeBound(*result); got != tt.want {
					t.Errorf("%v: got %s, want %s (%s)", result.Kind, got, tt.want, result.Reason)
				}
				// The declaration's storage record is its one expected fact, checked below.
				scoped := *result
				scoped.Space = nil
				if tt.want != boundUnknown {
					symbol := "N"
					if tt.limit == "N" {
						symbol = "M"
					}
					wantSize := symbol + " = max(0, " + tt.limit + ")"
					if bound := result.Time; bound.Dimension.Definition != wantSize ||
						len(bound.Assumptions) > 0 || len(bound.Evidence) == 0 || carriesAForeignFact(scoped) {
						t.Errorf("%v: expected only unconditional time in %s, got %+v",
							result.Kind, wantSize, result)
					}
				}
			}
			switch {
			case tt.want == boundUnknown:
				if fn.Space != nil || loop.Space != nil {
					t.Errorf("%s: a refused shape states storage: fn=%v loop=%v", tt.name, fn.Space, loop.Space)
				}
			case fn.Space == nil:
				t.Errorf("%s: the declaration states no storage record", tt.name)
			default:
				requireLoopReuseSpace(t, tt.name, fn.Space, integerPairReuse)
				if loop.Space != nil {
					t.Errorf("%s: the loop carries a storage record the declaration alone states", tt.name)
				}
			}
			if tt.want != boundUnknown {
				if fn.Time.Dimension != loop.Time.Dimension {
					t.Error("function and loop dimensions differ")
				}
				if strings.Contains(strings.Join(loop.Time.Evidence, " "), "wrapped sum") {
					t.Error("a paired update need not be a sum")
				}
			}
			switch tt.name {
			case "StartedIndex", "ReadsGlobal", "ShortDeclares":
				if !strings.Contains(loop.Reason, "could not prove this loop's total cost") {
					t.Errorf("unexpected reason %q", loop.Reason)
				}
			}
		})
	}
}
