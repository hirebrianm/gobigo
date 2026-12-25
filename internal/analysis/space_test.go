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
		// A proved halving loop with a second parameter: the time rule lifts the bound,
		// while the storage rule states nothing for a signature it does not cover.
		{"loop outside the storage shape", "func F(x int, y int) int { for x>1 { x/=2 }; return x }"},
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

// TestSpaceProvesSliceSum covers the shapes the rules state a third measure for: the
// slice sums, in which the invocation's storage is its own Θ(1) beside the Θ(n) of the
// elements the slice already holds, and the guarded counts, which hold the same record
// because a guard decides which elements the counter takes and never how much storage
// the invocation sets aside.
//
// Each case is a renaming, a header spelling or an accumulator spelling of one of those
// shapes, and the size it expects is the very one the declaration's time bound carries,
// so the two measures and the bound name one input size and never two. The leading 1 is
// what makes the measure true at a length of zero — a nil or empty slice gives the count
// zero and a guard evaluates not at all, yet the fixed working storage and the returned
// counter remain — which no evaluation of a length establishes and no fixture can change.
func TestSpaceProvesSliceSum(t *testing.T) {
	tests := []struct {
		name      string
		declName  string
		decl      string
		dimension analysis.Dimension
	}{
		{
			name: "canonical", declName: "Sum",
			decl:      "func Sum(values []int) int { total := 0; for _, v := range values { total += v }; return total }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name: "renamed", declName: "Total",
			decl:      "func Total(xs []int) int { sum := 0; for _, x := range xs { sum += x }; return sum }",
			dimension: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
		},
		{
			name: "parameter owns n", declName: "Sum",
			decl:      "func Sum(n []int) int { total := 0; for _, v := range n { total += v }; return total }",
			dimension: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
		},
		{
			name: "range key", declName: "IndexSum",
			decl:      "func IndexSum(xs []int) int { total := 0; for i := range xs { total += xs[i] }; return total }",
			dimension: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
		},
		{
			name: "bare var accumulator", declName: "Sum",
			decl:      "func Sum(values []int) int { var total int; for _, v := range values { total += v }; return total }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name: "bare var accumulator, range key", declName: "IndexSum",
			decl:      "func IndexSum(xs []int) int { var total int; for i := range xs { total += xs[i] }; return total }",
			dimension: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
		},
		{
			name: "range key, parameter owns n", declName: "IndexSum",
			decl:      "func IndexSum(n []int) int { total := 0; for i := range n { total += n[i] }; return total }",
			dimension: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
		},
		{
			name: "guarded count", declName: "CountPositive",
			decl:      "func CountPositive(values []int) int { count := 0; for _, v := range values { if v > 0 { count++ } }; return count }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name: "guarded count, bare var counter", declName: "CountPositive",
			decl:      "func CountPositive(values []int) int { var count int; for _, v := range values { if v > 0 { count++ } }; return count }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name: "guarded count, parameter owns n", declName: "CountPositive",
			decl:      "func CountPositive(n []int) int { count := 0; for _, v := range n { if v > 0 { count = 1 + count } }; return count }",
			dimension: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
		},
		{
			name: "guarded count, range key", declName: "CountPositive",
			decl:      "func CountPositive(xs []int) int { c := 0; for i := range xs { if xs[i] > 0 { c += 1 } }; return c }",
			dimension: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.decl)
			result := declarationOf(t, report, tt.declName)
			space := result.Space
			if space == nil {
				t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
			}
			if !space.Supported() {
				t.Error("the space record is not supported")
			}
			if space.Total == nil {
				t.Fatal("the declaration states no total space")
			}
			total := *space.Total
			if !total.Supported() {
				t.Error("the total measure is not supported")
			}
			if total.Kind != analysis.Theta || total.Expression != "1 + "+tt.dimension.Symbol {
				t.Errorf("total = %s(%s), want Θ(1 + %s)", total.Kind, total.Expression, tt.dimension.Symbol)
			}
			if total.Growth != analysis.GrowthLinear {
				t.Errorf("total growth = %v, want linear", total.Growth)
			}
			if total.Certainty != analysis.CertaintyEstablished {
				t.Errorf("total certainty = %v, want established", total.Certainty)
			}
			if len(total.Assumptions) != 0 {
				t.Errorf("total carries %d assumptions, want none: %v", len(total.Assumptions), total.Assumptions)
			}
			if len(total.Evidence) == 0 {
				t.Error("the total measure carries no evidence")
			}
			if total.Dimension != tt.dimension {
				t.Errorf("total dimension = %+v, want %+v", total.Dimension, tt.dimension)
			}
			if total.InnerDimension.Symbol != "" || total.InnerDimension.Definition != "" {
				t.Errorf("the total measure states a second size: %+v", total.InnerDimension)
			}
			// The size is one size. The bound the declaration reports and the measure
			// beside it are stated in the same letter over the same parameter.
			if result.Time.Dimension != tt.dimension {
				t.Errorf("time dimension = %+v, want %+v", result.Time.Dimension, tt.dimension)
			}
			if result.Time.Expression != total.Expression {
				t.Errorf("time expression = %q, want %q", result.Time.Expression, total.Expression)
			}
			wantMeasure(t, "additional space", space.Additional)
			wantMeasure(t, "output space", space.Output)
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			if len(space.Evidence) != 3 {
				t.Errorf("the space record carries %d evidence entries, want 3: %v",
					len(space.Evidence), space.Evidence)
			}
			for _, entry := range space.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Error("the space evidence holds a blank entry")
				}
			}
			// The record belongs to the declaration alone, so neither the loop the
			// accumulation or guard sits in nor a statement inside the body carries
			// storage of its own.
			for _, other := range report.Results {
				if other.Space != nil && other.Kind != analysis.TargetFunction {
					t.Errorf("the %s result %q states storage:\n%s", other.Kind, other.Name,
						dumpResults(report))
				}
			}
		})
	}
}

// TestSpaceSumRefusals keeps the third measure on the one shape. Each case is the
// canonical sum or its range-key form with a single edit, and every one of them
// states no storage at all, because the shape proof is a precondition of all three
// measures and not of one.
func TestSpaceSumRefusals(t *testing.T) {
	tests := []struct{ name, src string }{
		{"last value only", "func Sum(values []int) int { t:=0; for _, v:=range values { t=v }; return t }"},
		{"wrong operator", "func Sum(values []int) int { t:=0; for _, v:=range values { t-=v }; return t }"},
		{"wrong operand", "func Sum(values []int) int { t:=0; for _, v:=range values { t+=v+1 }; return t }"},
		{"index only", "func Sum(values []int) int { t:=0; for i:=range values { t+=i }; return t }"},
		{"named slice type", "type Ints []int\nfunc Sum(values Ints) int { total := 0; for _, v := range values { total += v }; return total }"},
		{"alias", "type Ints = []int\nfunc Sum(values Ints) int { total := 0; for _, v := range values { total += v }; return total }"},
		{"second parameter", "func Sum(values []int, limit int) int { total := 0; for _, v := range values { total += v }; return total }"},
		{"named result", "func Sum(values []int) (total int) { for _, v := range values { total += v }; return }"},
		{"two results", "func Sum(values []int) (int, int) { total := 0; for _, v := range values { total += v }; return total, total }"},
		{"other element type", "func Sum(values []int64) int { total := int64(0); for _, v := range values { total += v }; return int(total) }"},
		{"receiver", "type Box struct{ values []int }\nfunc (b Box) Sum() int { total := 0; for _, v := range b.values { total += v }; return total }"},
		{"generic", "func Sum[T ~[]int](values T) int { total := 0; for _, v := range values { total += v }; return total }"},
		{"key-only header", "func Sum(values []int) int { total := 0; for i := range values { total += i }; return total }"},
		{"offset index", "func Sum(values []int) int { total := 0; for i := range values { total += values[i+1] }; return total }"},
		{"extra operand", "func Sum(values []int) int { total := 0; for i := range values { total += values[i]+1 }; return total }"},
		{"other slice", "var other = []int{1}\nfunc Sum(values []int) int { total := 0; for i := range values { total += other[i] }; return total }"},
		{"shadowed key", "func Sum(values []int) int { total := 0; for i := range values { i := i; total += values[i] }; return total }"},
		{"key shadows accumulator", "func Sum(values []int) int { total := 0; for total := range values { total += values[total] }; return total }"},
		{"assignment header", "func Sum(values []int) int { total := 0; for _, _ = range values { total++ }; return total }"},
		{"ranged through len", "func Sum(values []int) int { total := 0; for _, v := range values[:len(values)] { total += v }; return total }"},
		{"ranged global", "var seed = []int{1}\nfunc Sum(values []int) int { total := 0; for _, v := range seed { total += v }; return total }"},
		{"global accumulator", "var total = 0\nfunc Sum(values []int) int { for _, v := range values { total += v }; return total }"},
		{"extra statement", "func Sum(values []int) int { total := 0; for _, v := range values { total += v }; total = 0; return total }"},
		{"explicit var initializer", "func Sum(values []int) int { var total int = 0; for _, v := range values { total += v }; return total }"},
		{"grouped var", "func Sum(values []int) int { var (total int); for _, v := range values { total += v }; return total }"},
		{"bare package var", "var total int\nfunc Sum(values []int) int { for _, v := range values { total += v }; return total }"},
		{"nonzero initializer", "func Sum(values []int) int { total := 1; for _, v := range values { total += v }; return total }"},
		{"second loop", "func Sum(values []int) int { total := 0; for _, v := range values { total += v }; for range values { total++ }; return total }"},
		{"body mutates input", "func Sum(values []int) int { total := 0; for _, v := range values { values[0] = v; total += v }; return total }"},
		{"shadowed value", "func Sum(values []int) int { total := 0; for _, v := range values { v := v; total += v }; return total }"},
		{"rebound in body", "func Sum(values []int) int { total := 0; for _, v := range values { total = total + v }; return total }"},
		{"return of another expression", "func Sum(values []int) int { total := 0; for _, v := range values { total += v }; return total + 0 }"},
		{"closure in body", "func Sum(values []int) int { total := 0; add := func() { for _, v := range values { total += v } }; add(); return total }"},
		{"ill-typed", "func Sum(values []int) int { total := 0; for _, v := range values { total += v }; return total + \"s\" }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			// Only the last case is about a problem the checker reported. The rest are
			// well typed, so each refuses on its shape and not on missing evidence.
			if report.IllTyped != (tt.name == "ill-typed") {
				t.Fatalf("the fixture's type errors are not what this case is about: %v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// TestSpaceSumShapeIsSeparateFromTime covers the separation the third measure rests
// on. A named slice type still ranges over a slice of fixed-width scalars, so the
// time rule proves Θ(1 + n) for it, while the storage rule asks for the plain []int
// spelling and states nothing. A supported growing bound is therefore not a storage
// claim, in either direction.
func TestSpaceSumShapeIsSeparateFromTime(t *testing.T) {
	const src = "package demo\n\ntype Ints []int\n\n" +
		"// Sum adds a named slice.\n" +
		"func Sum(values Ints) int {\n" +
		"\ttotal := 0\n" +
		"\tfor _, v := range values {\n" +
		"\t\ttotal += v\n" +
		"\t}\n" +
		"\treturn total\n" +
		"}\n"
	report, _ := analyzeSource(t, src)
	result := declarationOf(t, report, "Sum")
	if got := describeBound(result); got != "Θ(1 + n)/established" {
		t.Errorf("Sum bound = %s, want Θ(1 + n)/established", got)
	}
	if result.Space != nil {
		t.Errorf("Sum states storage from a supported time:\n%s", dumpResults(report))
	}
}

// TestSpaceGuardedCountRefusals keeps the third measure off every near miss of the
// guarded count. Each case is the canonical count or one of the forms the conditional
// rule admits with a single edit, and every one of them states no storage at all,
// because the shape proof is a precondition of all three measures and not of one.
func TestSpaceGuardedCountRefusals(t *testing.T) {
	tests := []struct{ name, src string }{
		{"another local advanced", "func CountPositive(values []int) int { count := 0; other := 0; for _, v := range values { if v > 0 { other++ } }; return count }"},
		{"another local returned", "func CountPositive(values []int) int { count := 0; other := 0; for _, v := range values { if v > 0 { count++ } }; return other }"},
		{"nonzero initializer", "func CountPositive(values []int) int { count := 1; for _, v := range values { if v > 0 { count++ } }; return count }"},
		{"second parameter", "func CountPositive(values []int, limit int) int { count := 0; for _, v := range values { if v > 0 { count++ } }; return count }"},
		{"named result", "func CountPositive(values []int) (count int) { count = 0; for _, v := range values { if v > 0 { count++ } }; return }"},
		{"named slice type", "type Ints []int\nfunc CountPositive(values Ints) int { count := 0; for _, v := range values { if v > 0 { count++ } }; return count }"},
		{"alias", "type Ints = []int\nfunc CountPositive(values Ints) int { count := 0; for _, v := range values { if v > 0 { count++ } }; return count }"},
		// Package scope shadows the predeclared name, so the signature no longer spells
		// builtin int even though every line of the body type-checks against the alias.
		{"shadowed int", "type int = int32\nfunc CountPositive(values []int) int { var count int; for _, v := range values { if v > 0 { count++ } }; return count }"},
		{"unsigned element", "func CountPositive(values []uint) int { count := 0; for _, v := range values { if v > 0 { count++ } }; return count }"},
		{"key header", "func CountPositive(values []int) int { count := 0; for i := range values { if i > 0 { count++ } }; return count }"},
		{"nonzero threshold", "func CountPositive(values []int) int { count := 0; for _, v := range values { if v > 1 { count++ } }; return count }"},
		{"non-unit step", "func CountPositive(values []int) int { count := 0; for _, v := range values { if v > 0 { count += 2 } }; return count }"},
		{"an else clause", "func CountPositive(values []int) int { count := 0; for _, v := range values { if v > 0 { count++ } else { count-- } }; return count }"},
		{"shadowed value", "func CountPositive(values []int) int { count := 0; for _, v := range values { v := v; if v > 0 { count++ } }; return count }"},
		{"extra statement", "func CountPositive(values []int) int { count := 0; for _, v := range values { if v > 0 { count++ } }; count = 0; return count }"},
		{"keyed guard, another local advanced", "func CountPositive(xs []int) int { c := 0; other := 0; for i := range xs { if xs[i] > 0 { other += 1 } }; return c }"},
		{"keyed guard, another local returned", "func CountPositive(xs []int) int { c := 0; other := 0; for i := range xs { if xs[i] > 0 { c += 1 } }; return other }"},
		{"keyed guard, offset index", "func CountPositive(xs []int) int { c := 0; for i := range xs { if xs[i+1] > 0 { c += 1 } }; return c }"},
		{"keyed guard, key compared", "func CountPositive(xs []int) int { c := 0; for i := range xs { if i > 0 { c += 1 } }; return c }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			if report.IllTyped {
				t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// sumSpace is a record shaped exactly like the one the rules build for the canonical
// slice sum, so a case below can break one half of it and be sure the rest holds.
func sumSpace() analysis.Space {
	space := coherentSpace()
	total := analysis.Bound{
		Kind:       analysis.Theta,
		Expression: "1 + n",
		Growth:     analysis.GrowthLinear,
		Dimension:  analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		Certainty:  analysis.CertaintyEstablished,
		Evidence:   []string{"the n elements the one ranged slice parameter holds"},
	}
	space.Total = &total
	space.Evidence = append(space.Evidence, total.Evidence[0])
	return space
}

// TestSpaceSupportedRefusesMalformedTotals checks the same gate over the third
// measure. Each case breaks exactly one typed half of a record the proof would
// establish, and none of them may render, so no consumer can print a total space
// field for a measure the rules did not prove. No case is decided by reading a
// rendered sentence.
func TestSpaceSupportedRefusesMalformedTotals(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"constant growth", func(s *analysis.Space) { s.Total.Growth = analysis.GrowthConstant }},
		{"no growth", func(s *analysis.Space) { s.Total.Growth = analysis.GrowthNone }},
		{"simplified expression", func(s *analysis.Space) { s.Total.Expression = "n" }},
		{"foreign symbol", func(s *analysis.Space) { s.Total.Expression = "1 + m" }},
		{"empty expression", func(s *analysis.Space) { s.Total.Expression = "" }},
		{"upper bound", func(s *analysis.Space) { s.Total.Kind = analysis.BigO }},
		{"unknown kind", func(s *analysis.Space) { s.Total.Kind = analysis.Unknown }},
		{"colliding symbol", func(s *analysis.Space) {
			s.Total.Dimension = analysis.Dimension{Name: "n", Symbol: "n", Definition: "n = len(n)"}
			s.Total.Expression = "1 + n"
		}},
		{"foreign definition", func(s *analysis.Space) { s.Total.Dimension.Definition = "n = len(xs)" }},
		{"unnamed parameter", func(s *analysis.Space) {
			s.Total.Dimension = analysis.Dimension{Name: "", Symbol: "n", Definition: "n = len()"}
		}},
		{"second dimension", func(s *analysis.Space) {
			s.Total.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}
		}},
		{"conditional certainty", func(s *analysis.Space) { s.Total.Certainty = analysis.CertaintyConditional }},
		{"assumption", func(s *analysis.Space) { s.Total.Assumptions = []string{"len is the built-in"} }},
		{"no measure evidence", func(s *analysis.Space) { s.Total.Evidence = nil }},
		{"blank measure evidence", func(s *analysis.Space) { s.Total.Evidence = []string{" "} }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one entry into this loop" }},
	}
	coherent := sumSpace()
	if !coherent.Supported() {
		t.Fatal("the coherent record reads as unsupported, so the cases below prove nothing")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := sumSpace()
			tc.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// cloneAssumptionList is the pair of assumptions every clone measure carries. A
// fresh slice is returned each time, matching the rules, so a case below can
// corrupt one measure's assumptions without touching another's.
func cloneAssumptionList() []string {
	return []string{"make, len and copy resolve to the built-ins", "allocation succeeds"}
}

// cloneSpace is a record shaped exactly like the one the rules build for the
// canonical slice clone: a conditional Θ(1) working measure, a conditional Θ(n)
// output measure, and a conditional Θ(n) cumulative allocation over the same
// size, with no total. A case below can break one half of it and be sure the
// rest holds.
func cloneSpace() analysis.Space {
	dimension := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	working := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1",
		Growth:      analysis.GrowthConstant,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"a fixed logical call frame plus fixed-width locals, excluding inputs and results"},
		Assumptions: cloneAssumptionList(),
	}
	output := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "n",
		Growth:      analysis.GrowthLinearElements,
		Dimension:   dimension,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"the n logical result elements allocated by make"},
		Assumptions: cloneAssumptionList(),
	}
	allocation := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "n",
		Growth:      analysis.GrowthLinearElements,
		Dimension:   dimension,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"the n logical backing elements make allocates once per invocation"},
		Assumptions: cloneAssumptionList(),
	}
	return analysis.Space{
		Additional:           working,
		Output:               output,
		CumulativeAllocation: &allocation,
		Scope:                analysis.SpaceScope,
		Evidence: []string{
			"a fixed logical call frame plus fixed-width locals, excluding inputs and results",
			"the n logical result elements allocated by make",
			"make allocates the result backing store, copy writes into it without allocating",
		},
	}
}

// TestSpaceSupportedRefusesMalformedClones checks the same gate over the slice
// clone record. A cumulative allocation marks the record as a clone proof, so
// each case breaks exactly one half of that proof — a missing or extra measure, a
// mixed certainty, a mismatched size, a different assumption — and none of them
// may render, so no consumer can print a clone space field for a record the rules
// did not prove whole. The scalar/sum path never admits a clone measure, and the
// clone path never admits a scalar one, so a mixed record is refused either way.
func TestSpaceSupportedRefusesMalformedClones(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"missing success assumption", func(s *analysis.Space) { s.CumulativeAllocation.Assumptions[1] = "" }},
		{"wrong allocation growth", func(s *analysis.Space) { s.CumulativeAllocation.Growth = analysis.GrowthLinear }},
		{"different input", func(s *analysis.Space) {
			s.CumulativeAllocation.Dimension = analysis.Dimension{Name: "other", Symbol: "n", Definition: "n = len(other)"}
		}},
		{"missing allocation", func(s *analysis.Space) { s.CumulativeAllocation = nil }},
		{"with a total", func(s *analysis.Space) {
			total := analysis.Bound{
				Kind:       analysis.Theta,
				Expression: "1 + n",
				Growth:     analysis.GrowthLinear,
				Dimension:  analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
				Certainty:  analysis.CertaintyEstablished,
				Evidence:   []string{"the n input elements count once"},
			}
			s.Total = &total
		}},
		{"mixed scalar working", func(s *analysis.Space) {
			s.Additional = analysis.Bound{
				Kind:       analysis.Theta,
				Expression: "1",
				Growth:     analysis.GrowthConstant,
				Certainty:  analysis.CertaintyEstablished,
				Evidence:   []string{"a call frame and fixed-width locals"},
			}
		}},
		{"working established", func(s *analysis.Space) { s.Additional.Certainty = analysis.CertaintyEstablished }},
		{"output setup class", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"output constant class", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthConstant }},
		{"allocation setup class", func(s *analysis.Space) { s.CumulativeAllocation.Growth = analysis.GrowthLinear }},
		{"mismatched allocation size", func(s *analysis.Space) {
			s.CumulativeAllocation.Dimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}
			s.CumulativeAllocation.Expression = "m"
		}},
		{"foreign output size", func(s *analysis.Space) {
			s.Output.Dimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}
			s.Output.Expression = "m"
		}},
		{"inner output size", func(s *analysis.Space) {
			s.Output.InnerDimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}
		}},
		{"inconsistent assumptions", func(s *analysis.Space) { s.Output.Assumptions = []string{"only one"} }},
		{"extra assumption", func(s *analysis.Space) {
			s.CumulativeAllocation.Assumptions = append(cloneAssumptionList(), "extra")
		}},
		{"reordered assumptions", func(s *analysis.Space) {
			s.Additional.Assumptions = []string{"allocation succeeds", "make, len and copy resolve to the built-ins"}
		}},
		{"expression disagrees", func(s *analysis.Space) { s.Output.Expression = "1 + n" }},
		{"upper bound output", func(s *analysis.Space) { s.Output.Kind = analysis.BigO }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"blank joint evidence", func(s *analysis.Space) { s.Evidence = []string{" "} }},
		{"no allocation evidence", func(s *analysis.Space) { s.CumulativeAllocation.Evidence = nil }},
		{"blank working evidence", func(s *analysis.Space) { s.Additional.Evidence = []string{""} }},
		{"empty scope", func(s *analysis.Space) { s.Scope = "" }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one entry into this loop" }},
	}
	coherent := cloneSpace()
	if !coherent.Supported() {
		t.Fatal("the coherent clone record reads as unsupported, so the cases below prove nothing")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := cloneSpace()
			tc.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// mapAssumptionList is the pair of assumptions every map measure carries, a fresh
// slice each time so a case below can corrupt one without touching another's.
func mapAssumptionList() []string {
	return []string{"make resolves to the built-in", "allocation succeeds"}
}

// mapSpace builds a record shaped like the one the rules build for the frequency
// map: a conditional Θ(1 + d) peak beside a conditional Θ(1) output, neither a
// total nor a cumulative allocation.
func mapSpace() analysis.Space {
	dimension := analysis.Dimension{
		Name:       "values",
		Symbol:     "d",
		Definition: "d = number of distinct values in values, 0 <= d <= len(values)",
	}
	return analysis.Space{
		Additional: analysis.Bound{
			Kind:        analysis.Theta,
			Expression:  "1 + d",
			Growth:      analysis.GrowthLinear,
			Dimension:   dimension,
			Certainty:   analysis.CertaintyConditional,
			Evidence:    []string{"one fixed-size logical entry per distinct key in the input"},
			Assumptions: mapAssumptionList(),
		},
		Output: analysis.Bound{
			Kind:        analysis.Theta,
			Expression:  "1",
			Growth:      analysis.GrowthConstant,
			Certainty:   analysis.CertaintyConditional,
			Evidence:    []string{"one fixed-width scalar returned"},
			Assumptions: mapAssumptionList(),
		},
		Scope:    analysis.SpaceScope,
		Evidence: []string{"one fixed-size logical entry per distinct key in the input"},
	}
}

// TestConditionalMeasureSelectsOneMeasure checks the one selection every consumer
// reads: a valid conditional clone yields its output measure and a valid
// conditional map its peak measure, both carried by the record itself, while a nil
// record, an unsupported record, and an unconditional scalar or sum proof yield
// none.
func TestConditionalMeasureSelectsOneMeasure(t *testing.T) {
	clone := cloneSpace()
	if got := clone.ConditionalMeasure(); got != &clone.Output {
		t.Error("a valid conditional clone does not select its own output measure")
	}
	mapRecord := mapSpace()
	if got := mapRecord.ConditionalMeasure(); got != &mapRecord.Additional {
		t.Error("a valid conditional map does not select its own peak measure")
	}
	// The selected measure is the record's own, so a caller reads what the proof
	// stated rather than a copy of it.
	if got := clone.ConditionalMeasure(); got != nil {
		got.Expression = "mutated"
		if clone.Output.Expression != "mutated" {
			t.Error("the selected clone measure is a copy, not the record's own")
		}
	}
	var nilSpace *analysis.Space
	if nilSpace.ConditionalMeasure() != nil {
		t.Error("a nil record selects a measure")
	}
	scalar := coherentSpace()
	sum := sumSpace()
	for name, record := range map[string]*analysis.Space{
		"scalar": &scalar,
		"sum":    &sum,
	} {
		if got := record.ConditionalMeasure(); got != nil {
			t.Errorf("%s: an unconditional record selects %s(%s)", name, got.Kind, got.Expression)
		}
	}
	for _, tc := range []struct {
		name   string
		record *analysis.Space
	}{
		{"empty", &analysis.Space{}},
		{"broken clone", brokenClone()},
		{"foreign map", foreignMap()},
		{"malformed scalar", brokenScalar(&scalar)},
		{"malformed sum", brokenSum(&sum)},
		{"foreign scope", foreignScope(&clone)},
	} {
		if tc.record.Supported() {
			t.Fatalf("%s: the record reads as supported, so this case proves nothing", tc.name)
		}
		if got := tc.record.ConditionalMeasure(); got != nil {
			t.Errorf("%s: a malformed record selects %s(%s)", tc.name, got.Kind, got.Expression)
		}
	}
}

// brokenClone is a clone record with one of its three measures removed, which the
// clone gate refuses.
func brokenClone() *analysis.Space {
	record := cloneSpace()
	record.CumulativeAllocation = nil
	return &record
}

// foreignMap is a map record whose peak states a different size, which the map gate
// refuses.
func foreignMap() *analysis.Space {
	record := mapSpace()
	record.Additional.Dimension = analysis.Dimension{Name: "xs", Symbol: "m", Definition: "m = len(xs)"}
	record.Additional.Expression = "1 + m"
	return &record
}

// brokenScalar takes a measure's certainty away from a scalar proof, so the record
// is supported by neither path.
func brokenScalar(record *analysis.Space) *analysis.Space {
	record.Output.Certainty = analysis.CertaintyUnknown
	return record
}

// brokenSum breaks a sum proof the same way, and a sum's total cannot rescue a
// measure that asserts nothing.
func brokenSum(record *analysis.Space) *analysis.Space {
	record.Additional.Certainty = analysis.CertaintyUnknown
	return record
}

// foreignScope states what the measures are measured over as something the rules
// never state, which every record refuses.
func foreignScope(record *analysis.Space) *analysis.Space {
	record.Scope = "one entry into this loop"
	return record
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
