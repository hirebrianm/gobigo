package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// declarationOf returns the one result of a named function declaration, and fails
// when the report holds none.
func declarationOf(t *testing.T, report analysis.Report, name string) analysis.Result {
	t.Helper()
	for _, result := range report.Results {
		if result.Kind == analysis.TargetFunction && result.Name == name {
			return result
		}
	}
	t.Fatalf("report holds no declaration named %q:\n%s", name, dumpResults(report))
	return analysis.Result{}
}

// wantMeasure asserts one supported constant measure of a space record.
func wantMeasure(t *testing.T, label string, measure analysis.Bound) {
	t.Helper()
	if !measure.Supported() {
		t.Errorf("%s: bound is not supported", label)
		return
	}
	if measure.Kind != analysis.Theta || measure.Expression != "1" {
		t.Errorf("%s: bound = %s(%s), want Θ(1)", label, measure.Kind, measure.Expression)
	}
	if measure.Growth != analysis.GrowthConstant {
		t.Errorf("%s: growth = %v, want constant", label, measure.Growth)
	}
	if measure.Certainty != analysis.CertaintyEstablished {
		t.Errorf("%s: certainty = %v, want established", label, measure.Certainty)
	}
	if len(measure.Assumptions) != 0 {
		t.Errorf("%s: %d assumptions, want none: %v", label, len(measure.Assumptions), measure.Assumptions)
	}
	if len(measure.Evidence) == 0 {
		t.Errorf("%s: measure carries no evidence", label)
	}
	if measure.Dimension.Symbol != "" || measure.InnerDimension.Symbol != "" {
		t.Errorf("%s: a space measure states an input size: %+v", label, measure.Dimension)
	}
}

func TestSpaceProvesScalarDeclaration(t *testing.T) {
	tests := []struct{ name, decl, src string }{
		{"scalar local", "Twice", "func Twice(x int) int { y := x+x; return y }"},
		{"sole return", "Twice", "func Twice(x int) int { return x+x }"},
		{"no inputs", "Answer", "func Answer() int { return 42 }"},
		{"grouped named type", "Sum", "type Count int\nfunc Sum(a,b Count) Count { total:=a+b; return total }"},
		{"unnamed", "Twice", "func Twice(int) int { return 1 }"},
		{"multiple unnamed", "Sum", "func Sum(int, int) int { return 1 }"},
		{"comparison", "Less", "func Less(x,y int) bool { return x < y }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			space := declarationOf(t, report, tt.decl).Space
			if space == nil {
				t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
			}
			if !space.Supported() {
				t.Errorf("the space record is not supported")
			}
			wantMeasure(t, "additional space", space.Additional)
			wantMeasure(t, "output space", space.Output)
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			if len(space.Evidence) != 2 {
				t.Errorf("the space record carries %d evidence entries, want 2: %v",
					len(space.Evidence), space.Evidence)
			}
			for _, entry := range space.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Errorf("the space evidence holds a blank entry")
				}
			}
		})
	}
}

func TestSpaceShapes(t *testing.T) {
	tests := []struct{ name, src string }{
		{"unused slice", "func F(x []int) int { return 1 }"},
		{"receiver", "type T int\nfunc (t T) F(x int) int { return x+x }"},
		{"generic", "func F[T any](x int) int { return x }"},
		{"variadic", "func F(xs ...int) int { return 0 }"},
		{"two results", "func F(x int)(int,int) { return x,x }"},
		{"named result", "func F(x int)(y int) { return x }"},
		{"string", "func F(s string) string { return s }"},
		{"pointer", "func F(x *int) int { return *x }"},
		{"closure", "func F(x int) int { f:=func() int {return x+x}; return f() }"},
		{"branch", "func F(x int) int { if x>0 { return x+x }; return x }"},
		{"conversion", "func F(x int) int { y:=int(x); return y }"},
		{"global initializer", "var offset=1\nfunc F(x int) int { y:=x+offset; return y }"},
		{"global return", "var offset=1\nfunc F(x int) int { return x+offset }"},
		{"unresolved", "func F(x int) int { return x+missing }"},
		{"interface", "func F(x int) any { return x }"},
		{"map", "func F() map[int]int { return nil }"},
		{"ill-typed", "func F(x int) int { y:=x+x; return y+\"s\" }"},
		{"unused local", "func F(x int) int { y:=x+x; return x }"},
		{"division", "func F(x int) int { return 1/x }"},
		{"loop", "func F(x int) int { for x>1 { x/=2 }; return x }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// coherentSpace is a record shaped exactly like the one the rules build: both
// measures established Θ(1) with evidence of their own, over the invocation scope,
// with the two facts stated jointly.
func coherentSpace() analysis.Space {
	measure := func(fact string) analysis.Bound {
		return analysis.Bound{
			Kind:       analysis.Theta,
			Expression: "1",
			Growth:     analysis.GrowthConstant,
			Certainty:  analysis.CertaintyEstablished,
			Evidence:   []string{fact},
		}
	}
	return analysis.Space{
		Additional: measure("a call frame and fixed-width locals"),
		Output:     measure("one fixed-width scalar returned"),
		Scope:      analysis.SpaceScope,
		Evidence: []string{
			"a call frame and fixed-width locals",
			"one fixed-width scalar returned",
		},
	}
}

// TestSpaceSupportedRefusesIncoherentRecords checks the one gate every consumer reads.
// Each case breaks exactly one half of the record the proof establishes, and every one
// of them must read as asserting nothing, so no consumer renders a field for a
// malformed or half-proved fact.
func TestSpaceSupportedRefusesIncoherentRecords(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"absent additional", func(s *analysis.Space) { s.Additional = analysis.Bound{} }},
		{"absent output", func(s *analysis.Space) { s.Output = analysis.Bound{} }},
		{"unknown additional", func(s *analysis.Space) { s.Additional.Kind = analysis.Unknown }},
		{"linear growth", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"named input size", func(s *analysis.Space) {
			s.Additional.Dimension.Symbol = "n"
			s.Additional.Dimension.Definition = "n = len(xs)"
		}},
		{"named parameter", func(s *analysis.Space) { s.Output.Dimension.Name = "x" }},
		{"inner size", func(s *analysis.Space) { s.Additional.InnerDimension.Symbol = "m" }},
		{"conditional certainty", func(s *analysis.Space) {
			s.Output.Certainty = analysis.CertaintyConditional
		}},
		{"unexpected assumption", func(s *analysis.Space) { s.Output.Assumptions = []string{"extra condition"} }},
		{"upper bound", func(s *analysis.Space) { s.Output.Kind = analysis.BigO }},
		{"inconsistent expression", func(s *analysis.Space) { s.Additional.Expression = "n" }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"blank joint evidence", func(s *analysis.Space) { s.Evidence = []string{"  "} }},
		{"no individual evidence", func(s *analysis.Space) { s.Additional.Evidence = nil }},
		{"blank individual evidence", func(s *analysis.Space) { s.Output.Evidence = []string{""} }},
		{"empty scope", func(s *analysis.Space) { s.Scope = "" }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one execution of this statement" }},
	}
	if !coherentSpace().Supported() {
		t.Fatal("the coherent record reads as unsupported, so the cases below prove nothing")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := coherentSpace()
			tc.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// TestSpaceIsNotInferredFromConstantTime keeps the two proofs apart. Length reports
// a supported constant time and states no storage, because its parameter is a slice
// the storage rules do not admit.
func TestSpaceIsNotInferredFromConstantTime(t *testing.T) {
	const source = `package demo

// Length reports a slice length.
func Length(xs []int) int {
	n := len(xs)
	return n
}
`
	report, _ := analyzeSource(t, source)
	result := declarationOf(t, report, "Length")
	if got := describeBound(result); got != "Θ(1)/conditional" {
		t.Errorf("Length bound = %s, want Θ(1)/conditional", got)
	}
	if result.Space != nil {
		t.Errorf("Length states space from a constant time:\n%s", dumpResults(report))
	}
}

// TestSpaceDoesNotLeakToOtherTargets keeps the fact on the declaration it belongs
// to. No statement, expression, function literal, method, or sibling declaration
// carries one.
func TestSpaceDoesNotLeakToOtherTargets(t *testing.T) {
	const source = `package demo

// Twice doubles a scalar.
func Twice(x int) int {
	y := x + x
	return y
}

// Alone reports a slice length.
func Alone(xs []int) int {
	n := len(xs)
	return n
}
`
	report, _ := analyzeSource(t, source)
	proved := 0
	for _, result := range report.Results {
		if result.Space == nil {
			continue
		}
		proved++
		if result.Kind != analysis.TargetFunction || result.Name != "Twice" {
			t.Errorf("the %s result %q carries a space record:\n%s", result.Kind, result.Name,
				dumpResults(report))
		}
	}
	if proved != 1 {
		t.Errorf("%d results carry a space record, want 1:\n%s", proved, dumpResults(report))
	}
}
