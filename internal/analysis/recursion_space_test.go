package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// recursionSpaceFixture is the one declaration the rules state a stack measure for.
const recursionSpaceFixture = `package demo

// Depth counts the halvings of n down to one.
func Depth(n int) int {
	if n <= 1 {
		return 0
	}
	return 1 + Depth(n/2)
}
`

// TestRecursionStatesPeakLogicalStack covers the three measures the recursion proof
// states, over the renamings the rule allows.
//
// Reasoning: each outstanding invocation keeps one constant-size logical frame until its child
// returns and adds one after that child returns, so exactly 1 + ⌊log₂ N⌋ frames are outstanding at
// the deepest point, the base case included, and an input at or below one gives that single frame.
// The frames are part of the additional space and counted once there, the returned value is one
// fixed-width scalar, and every measure is established and unconditional, because the shape is
// settled by the file itself and by nothing a sibling file could change.
func TestRecursionStatesPeakLogicalStack(t *testing.T) {
	const owning = `package demo

func Depth(N int) int {
	if N <= 1 {
		return 0
	}
	return 1 + Depth(N/2)
}
`
	cases := map[string]struct {
		src    string
		name   string
		symbol string
	}{
		"the reference shape":              {src: recursionSpaceFixture, name: "Depth", symbol: "N"},
		"a parameter that owns the symbol": {src: owning, name: "Depth", symbol: "M"},
		"a guarded right shift":            {src: shiftFixture, name: "Depth", symbol: "N"},
		"a uint guarded right shift":       {src: uintShiftFixture, name: "Depth", symbol: "N"},
	}
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			space := declarationOf(t, report, testCase.name).Space
			if space == nil {
				t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
			}
			if !space.Supported() {
				t.Error("the space record is not supported")
			}
			if space.Stack == nil {
				t.Fatal("the record states no stack measure")
			}
			expression := "1 + log₂ " + testCase.symbol
			for name, measure := range map[string]analysis.Bound{
				"additional space": space.Additional,
				"stack space":      *space.Stack,
			} {
				if measure.Kind != analysis.Theta || measure.Expression != expression {
					t.Errorf("%s = %s(%s), want Θ(%s)", name, measure.Kind, measure.Expression, expression)
				}
				if measure.Growth != analysis.GrowthLogarithmic {
					t.Errorf("%s growth = %v, want logarithmic", name, measure.Growth)
				}
				if measure.Certainty != analysis.CertaintyEstablished {
					t.Errorf("%s certainty = %v, want established", name, measure.Certainty)
				}
				if len(measure.Assumptions) != 0 {
					t.Errorf("%s carries %d assumptions: %v", name, len(measure.Assumptions), measure.Assumptions)
				}
				if measure.Dimension.Symbol != testCase.symbol {
					t.Errorf("%s is stated in %+v, want the symbol %q", name, measure.Dimension, testCase.symbol)
				}
				if measure.InnerDimension != (analysis.Dimension{}) {
					t.Errorf("%s states a second size: %+v", name, measure.InnerDimension)
				}
				if len(measure.Evidence) == 0 {
					t.Errorf("%s carries no evidence", name)
				}
				if !measure.Supported() {
					t.Errorf("%s is not supported", name)
				}
			}
			wantMeasure(t, "output space", space.Output)
			if space.Total != nil || space.CumulativeAllocation != nil {
				t.Errorf("the record states a total or a cumulative allocation: %v %v",
					space.Total, space.CumulativeAllocation)
			}
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			// The evidence states what the proof establishes, clause by clause.
			var evidence strings.Builder
			for _, entry := range space.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Error("the space evidence holds a blank entry")
				}
				evidence.WriteString(entry)
			}
			for _, fact := range []string{
				// Only a non-base frame waits on a child, so the base case is counted
				// and not waited on.
				"only a non-base frame waits on a child",
				"the base frame has no child",
				"1 + ⌊log₂ " + testCase.symbol + "⌋",
				"including the base",
				"fixed size",
				"Θ(1 + log₂ " + testCase.symbol + ")",
				"output is Θ(1)",
				"predicts no physical stack bytes",
			} {
				if !strings.Contains(evidence.String(), fact) {
					t.Errorf("the space evidence does not state %q:\n%s", fact, evidence.String())
				}
			}
			// The size's own definition belongs to the record's size field and is not
			// restated in the evidence.
			if strings.Contains(evidence.String(), testCase.symbol+" = max(") {
				t.Errorf("the space evidence restates the size definition:\n%s", evidence.String())
			}
			// The record and its stack measure state the same facts, in their own
			// slices, so one cannot contradict the other about the base case.
			if !slices.Equal(space.Evidence, space.Stack.Evidence) {
				t.Errorf("the record's evidence and the stack measure's evidence differ:\n%q\n%q",
					space.Evidence, space.Stack.Evidence)
			}
			// The stack bound and the bound the declaration reports are the same growth in
			// the same size, and neither is derived from the other.
			bound := declarationOf(t, report, testCase.name).Time
			if bound.Expression != space.Stack.Expression || bound.Dimension != space.Stack.Dimension {
				t.Errorf("the time bound and the stack measure name different sizes: %v and %v",
					bound.Dimension, space.Stack.Dimension)
			}
		})
	}
}

// TestRecursionStackRefusesOtherShapes covers the declarations that state no stack measure.
//
// Reasoning: the frame count follows from one shape and nothing else. An ordinary iterative
// halving, a call of a scalar leaf, a wrapper around the recursion, a method and a malformed
// recurrence each leave the frame model unsettled, so the record either states nothing or states
// measures that carry no stack.
func TestRecursionStackRefusesOtherShapes(t *testing.T) {
	cases := map[string]struct {
		names []string
		decl  string
	}{
		"an iterative halving": {
			names: []string{"Loop"},
			decl:  "func Loop(n int) int {\n\tfor n > 1 {\n\t\tn = n / 2\n\t}\n\treturn n\n}",
		},
		"a call of a scalar leaf": {
			names: []string{"Twice"},
			decl:  "func Twice(x int) int { return x + x }",
		},
		"a wrapper around the recursion": {
			// Only the wrapper is asked about, because Depth keeps the measure of its own
			// shape and says nothing about the call of it.
			names: []string{"Outer"},
			decl:  "func Outer(n int) int {\n\treturn Depth(n) + 1\n}\n\nfunc Depth(n int) int {\n\tif n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)\n}",
		},
		"a method": {
			names: []string{"Levels"},
			decl:  "type box struct{}\n\nfunc (b box) Levels(n int) int {\n\tif n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + b.Levels(n/2)\n}",
		},
		"a malformed recurrence": {
			names: []string{"Shallow"},
			decl:  "func Shallow(n int) int {\n\tif n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Shallow(n/3)\n}",
		},
		"a mutual pair": {
			names: []string{"Even", "Odd"},
			decl:  "func Even(n int) int {\n\tif n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Odd(n/2)\n}\n\nfunc Odd(n int) int {\n\tif n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Even(n/2)\n}",
		},
		"a uint division": {
			names: []string{"Depth"},
			decl:  "func Depth(n uint) uint {\n\tif n <= 1 {\n\t\treturn 0\n\t}\n\treturn 1 + Depth(n/2)\n}",
		},
	}
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+testCase.decl)
			for _, name := range testCase.names {
				if space := declarationOf(t, report, name).Space; space != nil && space.Stack != nil {
					t.Errorf("%s states a stack measure:\n%s", name, dumpResults(report))
				}
			}
		})
	}
}

// TestSpaceSupportedRefusesStackGraftedOntoAnotherProof checks that a stack measure reaches
// the declaration that proved it and no other.
//
// Reasoning: each record below is a real proved proof of another shape, and each is handed the very
// stack measure the recursion proof builds. Nothing else about it changes, so the only thing that
// can refuse the record is the rule that a stack measure belongs to the recursion alone. A record
// that accepted one would render a field no proof of that shape establishes.
func TestSpaceSupportedRefusesStackGraftedOntoAnotherProof(t *testing.T) {
	cases := map[string]struct{ name, decl string }{
		"a scalar function": {
			name: "Twice",
			decl: "func Twice(x int) int { return x + x }",
		},
		"a slice sum": {
			name: "Sum",
			decl: "func Sum(values []int) int { total := 0; for _, v := range values { total += v }; return total }",
		},
		"a slice clone": {
			name: "Clone",
			decl: "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out }",
		},
		"a frequency map": {
			name: "CountEqualPairs",
			decl: "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
	}
	for label, testCase := range cases {
		t.Run(label, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+testCase.decl)
			result := declarationOf(t, report, testCase.name)
			space := result.Space
			if space == nil || !space.Supported() {
				t.Fatalf("the declaration states no supported record of its own:\n%s", dumpResults(report))
			}
			if space.Stack != nil {
				t.Fatal("the proof of this shape states a stack measure of its own")
			}
			grafted := *space
			grafted.Stack = recursionProbe(t)
			if grafted.Supported() {
				t.Errorf("a stack measure grafted onto this proof reads as supported")
			}
		})
	}
}

// recursionProbe is the stack measure the recursion proof builds, taken from the one
// declaration that proves it, so the graft is a real measure and not an empty bound.
func recursionProbe(t *testing.T) *analysis.Bound {
	t.Helper()
	report, _ := analyzeSource(t, recursionSpaceFixture)
	space := declarationOf(t, report, "Depth").Space
	if space == nil || space.Stack == nil {
		t.Fatalf("the recursion states no stack measure to graft:\n%s", dumpResults(report))
	}
	stack := *space.Stack
	return &stack
}

// coherentRecursionSpace is a record shaped exactly like the one the rules build.
func coherentRecursionSpace(symbol string) analysis.Space {
	dimension := analysis.Dimension{
		Name:       "n",
		Symbol:     symbol,
		Definition: symbol + " = max(1, n)",
	}
	growing := func(fact string) analysis.Bound {
		return analysis.Bound{
			Kind:       analysis.Theta,
			Expression: "1 + log₂ " + symbol,
			Growth:     analysis.GrowthLogarithmic,
			Dimension:  dimension,
			Certainty:  analysis.CertaintyEstablished,
			Evidence:   []string{fact},
		}
	}
	stack := growing("the peak is exactly 1 + ⌊log₂ " + symbol + "⌋ frames")
	return analysis.Space{
		Additional: growing("the frames are the whole of the growth"),
		Output: analysis.Bound{
			Kind:       analysis.Theta,
			Expression: "1",
			Growth:     analysis.GrowthConstant,
			Certainty:  analysis.CertaintyEstablished,
			Evidence:   []string{"one fixed-width scalar returned"},
		},
		Stack:    &stack,
		Scope:    analysis.SpaceScope,
		Evidence: []string{"the frames are counted once in the additional space"},
	}
}

// TestSpaceSupportedRefusesMalformedRecursionRecords checks the recursion record against every
// way it can be malformed or grafted onto another proof. Each case breaks exactly one half of a
// record whose other halves are coherent, and every one of them must read as asserting nothing.
func TestSpaceSupportedRefusesMalformedRecursionRecords(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"missing stack", func(s *analysis.Space) { s.Stack = nil }},
		{"stack without a size", func(s *analysis.Space) { s.Stack.Dimension = analysis.Dimension{} }},
		{"stack over another symbol", func(s *analysis.Space) {
			s.Stack.Dimension.Symbol = "n"
			s.Stack.Expression = "1 + log₂ n"
		}},
		{"stack in the linear class", func(s *analysis.Space) { s.Stack.Growth = analysis.GrowthLinear }},
		{"stack over a len size", func(s *analysis.Space) {
			s.Additional.Dimension = analysis.Dimension{Name: "values", Symbol: "n",
				Definition: "n = len(values)"}
			s.Stack.Dimension = s.Additional.Dimension
			s.Additional.Expression = "1 + n"
			s.Additional.Growth = analysis.GrowthLinear
			s.Stack.Expression = "1 + n"
			s.Stack.Growth = analysis.GrowthLinear
		}},
		{"stack expression disagrees", func(s *analysis.Space) { s.Stack.Expression = "log₂ N" }},
		{"stack carries an inner size", func(s *analysis.Space) {
			s.Stack.InnerDimension = analysis.Dimension{Name: "m", Symbol: "m"}
		}},
		// Both measures forged coherently, so only the size's own definition can
		// refuse them. An unclamped size is not the one the recurrence counts in.
		{"unclamped definition", func(s *analysis.Space) {
			s.Additional.Dimension.Definition = "N = n"
			s.Stack.Dimension.Definition = "N = n"
		}},
		// Forged coherently again, with the symbol the rules reserve for a parameter
		// that already owns N. One letter never names two quantities.
		{"symbol collides with the parameter", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "N", Symbol: "N", Definition: "N = max(1, N)"}
			s.Additional.Dimension = dimension
			s.Stack.Dimension = dimension
			s.Additional.Expression = "1 + log₂ N"
			s.Stack.Expression = "1 + log₂ N"
		}},
		// Every other field coheres; only the parameter name is not an identifier.
		// A name that cannot name the declaration's own parameter refuses the size.
		{"parameter name is blank", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "_", Symbol: "N", Definition: "N = max(1, _)"}
			s.Additional.Dimension = dimension
			s.Stack.Dimension = dimension
		}},
		{"parameter name has a space", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "a b", Symbol: "N", Definition: "N = max(1, a b)"}
			s.Additional.Dimension = dimension
			s.Stack.Dimension = dimension
		}},
		{"parameter name is a keyword", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "for", Symbol: "N", Definition: "N = max(1, for)"}
			s.Additional.Dimension = dimension
			s.Stack.Dimension = dimension
		}},
		{"parameter name is an operator", func(s *analysis.Space) {
			dimension := analysis.Dimension{Name: "1", Symbol: "N", Definition: "N = max(1, 1)"}
			s.Additional.Dimension = dimension
			s.Stack.Dimension = dimension
		}},
		{"stack conditional", func(s *analysis.Space) {
			s.Stack.Certainty = analysis.CertaintyConditional
			s.Stack.Assumptions = []string{"the frame is fixed"}
		}},
		{"stack is an upper bound", func(s *analysis.Space) { s.Stack.Kind = analysis.BigO }},
		// A Kind this package has not named yet, so a relation added later cannot be
		// read as the exact Θ the proof builds. Bound.Supported accepts any non-Unknown
		// Kind, so only the measure's own kind check can refuse this.
		{"stack kind is not a named relation", func(s *analysis.Space) { s.Stack.Kind = analysis.Kind(99) }},
		{"additional kind is not a named relation", func(s *analysis.Space) {
			s.Additional.Kind = analysis.Kind(99)
		}},
		{"stack carries no evidence", func(s *analysis.Space) { s.Stack.Evidence = nil }},
		{"stack is unfilled", func(s *analysis.Space) { *s.Stack = analysis.Bound{} }},
		{"additional carries a total", func(s *analysis.Space) {
			s.Total = &s.Additional
		}},
		{"additional carries an allocation", func(s *analysis.Space) {
			s.CumulativeAllocation = &s.Additional
		}},
		{"output is not constant", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"output carries no evidence", func(s *analysis.Space) { s.Output.Evidence = nil }},
		{"output evidence is blank", func(s *analysis.Space) { s.Output.Evidence = []string{" ", "\t"} }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one execution of this statement" }},
	}
	coherent := coherentRecursionSpace("N")
	if !coherent.Supported() {
		t.Fatal("the coherent recursion record reads as unsupported, so the cases below prove nothing")
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			record := coherentRecursionSpace("N")
			testCase.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// TestProvedHalvingSizeAcceptsValidNamesAndRefusesBlanks covers the identifier rule the
// size carries with it. A real analyzed recursion supplies a valid identifier name, and a
// forged pair of the same additional and stack dimensions is refused unless the name is a
// nonblank Go identifier, so the symbol and definition checks alone cannot admit a blank,
// a keyword, or an operator.
//
// Reasoning: the reference shape proves a size over the parameter n and symbol N, the
// owning shape proves a size over the parameter N and symbol M, and a Unicode parameter
// name is a valid identifier and holds. Each forged case below changes only the name from
// an otherwise coherent record.
func TestProvedHalvingSizeAcceptsValidNamesAndRefusesBlanks(t *testing.T) {
	t.Run("a Unicode identifier holds", func(t *testing.T) {
		const src = `package demo

func Depth(αβ int) int {
	if αβ <= 1 {
		return 0
	}
	return 1 + Depth(αβ/2)
}
`
		report, _ := analyzeSource(t, src)
		space := declarationOf(t, report, "Depth").Space
		if space == nil || !space.Supported() {
			t.Fatalf("the Unicode-parameter recursion states no supported record:\n%s", dumpResults(report))
		}
		if space.Stack == nil || space.Stack.Dimension.Name != "αβ" {
			t.Fatalf("the stack measure is not stated over the Unicode parameter: %+v", space.Stack)
		}
	})

	t.Run("a parameter that owns N states its size in M", func(t *testing.T) {
		const owning = `package demo

func Depth(N int) int {
	if N <= 1 {
		return 0
	}
	return 1 + Depth(N/2)
}
`
		report, _ := analyzeSource(t, owning)
		space := declarationOf(t, report, "Depth").Space
		if space == nil || space.Stack == nil {
			t.Fatalf("the owning-parameter recursion states no stack measure:\n%s", dumpResults(report))
		}
		dimension := space.Stack.Dimension
		if dimension.Name != "N" || dimension.Symbol != "M" || dimension.Definition != "M = max(1, N)" {
			t.Errorf("dimension = %+v, want the N parameter stated in M", dimension)
		}
	})

	// A forged pair whose every other field coheres, differing only in the name, must be
	// refused unless the name is a nonblank identifier.
	for _, name := range []string{"_", "a b", "for", "1"} {
		dimension := analysis.Dimension{Name: name, Symbol: "N", Definition: "N = max(1, " + name + ")"}
		record := coherentRecursionSpace("N")
		record.Additional.Dimension = dimension
		record.Stack.Dimension = dimension
		if record.Supported() {
			t.Errorf("a forged dimension named %q reads as supported, want it refused", name)
		}
	}
}
