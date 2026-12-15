package analysis_test

import (
	"sort"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// mapDimensionText is the definition the rules build for the distinct count of a
// parameter of the given name, spelled out once here so the expectation is
// reviewable by hand.
func mapDimensionText(parameterName, symbol string) string {
	return symbol + " = number of distinct values in " + parameterName +
		", 0 <= " + symbol + " <= len(" + parameterName + ")"
}

// TestSpaceProvesFrequencyMap covers the declaration-level logical space proof for
// the frequency map of documentation section 7.7. Each case is a valid count of
// equal pairs, and every one of them reports two conditional measures over the
// invocation scope with the shared assumptions stated once for the whole proof.
// The time bound stays unknown, because the proof states storage only.
func TestSpaceProvesFrequencyMap(t *testing.T) {
	tests := []struct {
		name      string
		declName  string
		decl      string
		dimension analysis.Dimension
	}{
		{
			name: "canonical", declName: "CountEqualPairs",
			decl: "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
			dimension: analysis.Dimension{
				Name: "values", Symbol: "d",
				Definition: mapDimensionText("values", "d"),
			},
		},
		{
			name: "renamed", declName: "Pairs",
			decl: "func Pairs(xs []int) int { seen := make(map[int]int); tally := 0; for _, v := range xs { tally += seen[v]; seen[v]++ }; return tally }",
			dimension: analysis.Dimension{
				Name: "xs", Symbol: "d",
				Definition: mapDimensionText("xs", "d"),
			},
		},
		{
			name: "parameter owns d", declName: "CountEqualPairs",
			decl: "func CountEqualPairs(d []int) int { seen := make(map[int]int); count := 0; for _, v := range d { count += seen[v]; seen[v]++ }; return count }",
			dimension: analysis.Dimension{
				Name: "d", Symbol: "k",
				Definition: mapDimensionText("d", "k"),
			},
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
			// The peak additional space is Θ(1 + d), the setup-keeping linear class
			// over the distinct count, conditional on the two shared facts.
			if space.Additional.Kind != analysis.Theta {
				t.Errorf("additional kind = %v, want Θ", space.Additional.Kind)
			}
			if space.Additional.Expression != "1 + "+tt.dimension.Symbol {
				t.Errorf("additional expression = %q, want %q", space.Additional.Expression, "1 + "+tt.dimension.Symbol)
			}
			if space.Additional.Growth != analysis.GrowthLinear {
				t.Errorf("additional growth = %v, want linear", space.Additional.Growth)
			}
			if space.Additional.Dimension != tt.dimension {
				t.Errorf("additional dimension = %+v, want %+v", space.Additional.Dimension, tt.dimension)
			}
			if space.Additional.InnerDimension.Symbol != "" {
				t.Errorf("additional states a secondary size: %+v", space.Additional.InnerDimension)
			}
			if space.Additional.Certainty != analysis.CertaintyConditional {
				t.Errorf("additional certainty = %v, want conditional", space.Additional.Certainty)
			}
			wantMapAssumptions(t, "additional", space.Additional.Assumptions)
			if len(space.Additional.Evidence) == 0 {
				t.Error("additional carries no evidence")
			}
			// The output space is Θ(1), the one returned scalar, over no size.
			if space.Output.Kind != analysis.Theta || space.Output.Expression != "1" {
				t.Errorf("output bound = %s(%s), want Θ(1)", space.Output.Kind, space.Output.Expression)
			}
			if space.Output.Growth != analysis.GrowthConstant {
				t.Errorf("output growth = %v, want constant", space.Output.Growth)
			}
			if space.Output.Dimension.Symbol != "" || space.Output.InnerDimension.Symbol != "" {
				t.Errorf("output states a size: %+v", space.Output.Dimension)
			}
			if space.Output.Certainty != analysis.CertaintyConditional {
				t.Errorf("output certainty = %v, want conditional", space.Output.Certainty)
			}
			wantMapAssumptions(t, "output", space.Output.Assumptions)
			if len(space.Output.Evidence) == 0 {
				t.Error("output carries no evidence")
			}
			// The two measures state distinct facts, so their evidence differs.
			if len(space.Output.Evidence) >= len(space.Additional.Evidence) &&
				space.Output.Evidence[0] == space.Additional.Evidence[0] {
				t.Error("the two measures share one evidence clause")
			}
			if space.Total != nil {
				t.Error("the map states total space, want none")
			}
			if space.CumulativeAllocation != nil {
				t.Error("the map states cumulative allocation, want none")
			}
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			if len(space.Evidence) < 3 {
				t.Errorf("the space record carries %d evidence entries, want at least 3: %v",
					len(space.Evidence), space.Evidence)
			}
			// Time remains unknown, and its reason stays the analysis's own.
			if result.Supported() {
				t.Errorf("the declaration states a time bound:\n%s", dumpResults(report))
			}
			if result.Reason == "" {
				t.Error("the unknown time carries no reason")
			}
		})
	}
}

// wantMapAssumptions asserts one map measure lists exactly the two shared
// assumptions the frequency map proof is conditional on, in their stated order.
func wantMapAssumptions(t *testing.T, label string, assumptions []string) {
	t.Helper()
	want := []string{"make resolves to the built-in", "allocation succeeds"}
	if len(assumptions) != len(want) {
		t.Errorf("%s has %d assumptions, want %d: %v", label, len(assumptions), len(want), assumptions)
		return
	}
	for i := range want {
		if assumptions[i] != want[i] {
			t.Errorf("%s assumption %d = %q, want %q", label, i, assumptions[i], want[i])
		}
	}
}

// TestSpaceMapRefusals keeps the proof on the one shape. Each case is the canonical
// count with a single edit, and every one of them states no storage at all. The
// illTyped flag marks the one case the checker refuses outright; the rest are well
// typed, so each refuses on shape and identity rather than on a type error.
func TestSpaceMapRefusals(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		illTyped bool
	}{
		{
			name: "global range source",
			src:  "var all []int\nfunc CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range all { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "global map",
			src:  "var counts map[int]int\nfunc CountEqualPairs(values []int) int { seen := counts; count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "named slice type",
			src:  "type IntSlice []int\nfunc CountEqualPairs(values IntSlice) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "named map type",
			src:  "type IntMap map[int]int\nfunc CountEqualPairs(values []int) int { seen := make(IntMap); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			// A shadowed make cannot take a type argument, so this shape is ill typed
			// as well as refused by the built-in identity guard.
			name:     "shadowed make",
			src:      "type make map[int]int\nfunc CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
			illTyped: true,
		},
		{
			// Preserve the first statement so only the update differs.
			name: "decrement",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]-- }; return count }",
		},
		{
			// Plain assignment would discard the running count.
			name: "plain assignment to the counter",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count = seen[v]; seen[v]++ }; return count }",
		},
		{
			// The read is of another declaration's map, so the counter is fed from
			// outside the map this proof measures.
			name: "global map in the read",
			src:  "var other = map[int]int{7: 1}\nfunc CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += other[v]; seen[v]++ }; return count }",
		},
		{
			// The counter is the ranged value itself, so nothing counts the pairs.
			name: "ranged value accumulates",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { v += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "wrong order",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { seen[v]++; count += seen[v] }; return count }",
		},
		{
			name: "stale key",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[count]; seen[v]++ }; return count }",
		},
		{
			name: "size hint",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int, len(values)); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "extra body statement",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++; delete(seen, v) }; return count }",
		},
		{
			name: "wrong return",
			src:  "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count + 0 }",
		},
		{
			name: "receiver",
			src:  "type T struct{}\nfunc (T) CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "second parameter",
			src:  "func CountEqualPairs(values []int, limit int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[v]; seen[v]++ }; return count }",
		},
		{
			name: "named result",
			src:  "func CountEqualPairs(values []int) (count int) { seen := make(map[int]int); for _, v := range values { count += seen[v]; seen[v]++ }; return }",
		},
		{
			name:     "ill-typed",
			src:      "func CountEqualPairs(values []int) int { seen := make(map[int]int); count := 0; for _, v := range values { count += seen[\"x\"]; seen[v]++ }; return count }",
			illTyped: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			if report.IllTyped != tt.illTyped {
				t.Fatalf("IllTyped = %v, want %v: %v", report.IllTyped, tt.illTyped, report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// coherentMapSpace is a record shaped exactly like the one the rules build for the
// frequency map: a conditional linear measure over the distinct count beside a
// conditional constant output, both conditional on the same two assumptions, over
// the invocation scope, with the joint facts stated.
func coherentMapSpace() analysis.Space {
	assumptions := []string{"make resolves to the built-in", "allocation succeeds"}
	dimension := analysis.Dimension{
		Name: "values", Symbol: "d", Definition: mapDimensionText("values", "d"),
	}
	return analysis.Space{
		Additional: analysis.Bound{
			Kind:        analysis.Theta,
			Expression:  "1 + d",
			Growth:      analysis.GrowthLinear,
			Dimension:   dimension,
			Certainty:   analysis.CertaintyConditional,
			Evidence:    []string{"one fixed-size logical entry per distinct key"},
			Assumptions: append([]string{}, assumptions...),
		},
		Output: analysis.Bound{
			Kind:        analysis.Theta,
			Expression:  "1",
			Growth:      analysis.GrowthConstant,
			Certainty:   analysis.CertaintyConditional,
			Evidence:    []string{"one fixed-width scalar returned"},
			Assumptions: append([]string{}, assumptions...),
		},
		Scope: analysis.SpaceScope,
		Evidence: []string{
			"one fixed-size logical entry per distinct key in the input",
			"retained entries accumulate through the traversal with no deletion",
		},
	}
}

// TestSpaceSupportedRefusesMalformedMapRecords checks the gate over the map record.
// Each case breaks exactly one half of that proof — a missing or extra measure, a
// mixed certainty, a mismatched size, a different assumption — and none of them may
// render, so no consumer can print a map space field for a record the rules did not
// prove whole. The scalar/sum and clone paths never admit a map measure, and the map
// path never admits a clone or scalar one, so a mixed record is refused either way.
func TestSpaceSupportedRefusesMalformedMapRecords(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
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
		{"with cumulative allocation", func(s *analysis.Space) {
			allocation := analysis.Bound{
				Kind:        analysis.Theta,
				Expression:  "d",
				Growth:      analysis.GrowthLinearElements,
				Dimension:   s.Additional.Dimension,
				Certainty:   analysis.CertaintyConditional,
				Evidence:    []string{"the d logical elements make allocates once"},
				Assumptions: []string{"make resolves to the built-in", "allocation succeeds"},
			}
			s.CumulativeAllocation = &allocation
		}},
		{"clone assumptions on working", func(s *analysis.Space) {
			s.Additional.Assumptions = []string{"make, len and copy resolve to the built-ins", "allocation succeeds"}
		}},
		{"clone assumptions on output", func(s *analysis.Space) {
			s.Output.Assumptions = []string{"make, len and copy resolve to the built-ins", "allocation succeeds"}
		}},
		{"missing assumption", func(s *analysis.Space) { s.Output.Assumptions = s.Output.Assumptions[:1] }},
		{"reordered assumptions", func(s *analysis.Space) {
			s.Additional.Assumptions = []string{"allocation succeeds", "make resolves to the built-in"}
		}},
		{"extra assumption", func(s *analysis.Space) {
			s.Output.Assumptions = append(s.Output.Assumptions, "keys are comparable")
		}},
		{"working established", func(s *analysis.Space) { s.Additional.Certainty = analysis.CertaintyEstablished }},
		{"output established", func(s *analysis.Space) { s.Output.Certainty = analysis.CertaintyEstablished }},
		{"output carries a size", func(s *analysis.Space) { s.Output.Dimension = s.Additional.Dimension }},
		{"inner size", func(s *analysis.Space) {
			s.Additional.InnerDimension = analysis.Dimension{Name: "other", Symbol: "m", Definition: "m = len(other)"}
		}},
		{"length dimension", func(s *analysis.Space) {
			s.Additional.Dimension = analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
			s.Additional.Expression = "1 + n"
		}},
		{"unnamed parameter", func(s *analysis.Space) { s.Additional.Dimension.Name = "" }},
		{"definition disagrees", func(s *analysis.Space) { s.Additional.Dimension.Definition = "d = len(values)" }},
		{"symbol disagrees", func(s *analysis.Space) { s.Additional.Dimension.Symbol = "k" }},
		{"expression without setup", func(s *analysis.Space) { s.Additional.Expression = "d" }},
		{"element class", func(s *analysis.Space) { s.Additional.Growth = analysis.GrowthLinearElements }},
		{"upper bound", func(s *analysis.Space) { s.Additional.Kind = analysis.BigO }},
		{"mixed clone output", func(s *analysis.Space) {
			s.Output = analysis.Bound{
				Kind:        analysis.Theta,
				Expression:  "n",
				Growth:      analysis.GrowthLinearElements,
				Dimension:   analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
				Certainty:   analysis.CertaintyConditional,
				Evidence:    []string{"the n logical result elements allocated by make"},
				Assumptions: []string{"make, len and copy resolve to the built-ins", "allocation succeeds"},
			}
		}},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"blank joint evidence", func(s *analysis.Space) { s.Evidence = []string{" "} }},
		{"no working evidence", func(s *analysis.Space) { s.Additional.Evidence = nil }},
		{"empty scope", func(s *analysis.Space) { s.Scope = "" }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one entry into this loop" }},
	}
	coherent := coherentMapSpace()
	if !coherent.Supported() {
		t.Fatal("the coherent map record reads as unsupported, so the cases below prove nothing")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := coherentMapSpace()
			tc.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// TestMapLogicalEntryCount counts logical entries independently of the analyzer,
// across reference inputs, to check the model the proof states: one fixed-size
// entry per distinct key, duplicates update an existing entry, nothing is deleted,
// and the peak is one entry per distinct value, including the empty input where the
// entry count is zero. The distinct count is computed a second way, by sorting and
// deduplicating, so the expectation is not read from the same code that produces
// it. The acceptance test above ties the claimed bound Θ(1 + d) to this count.
func TestMapLogicalEntryCount(t *testing.T) {
	tests := []struct {
		name  string
		input []int
		wantD int
	}{
		{"empty", []int{}, 0},
		{"nil input", nil, 0},
		{"all equal", []int{7, 7, 7, 7}, 1},
		{"all distinct", []int{1, 2, 3, 4}, 4},
		{"mixed", []int{1, 1, 2, 1, 3, 3, 2, 4}, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen := make(map[int]int)
			peak := 0
			for _, v := range tt.input {
				seen[v]++
				if len(seen) > peak {
					peak = len(seen)
				}
			}
			sorted := append([]int{}, tt.input...)
			sort.Ints(sorted)
			distinct := 0
			for i, v := range sorted {
				if i == 0 || v != sorted[i-1] {
					distinct++
				}
			}
			if distinct != tt.wantD {
				t.Errorf("independent distinct count = %d, want %d", distinct, tt.wantD)
			}
			if peak != distinct {
				t.Errorf("peak entries = %d, want one per distinct value (%d)", peak, distinct)
			}
			if len(seen) != distinct {
				t.Errorf("final entries = %d, want the distinct keys only (%d)", len(seen), distinct)
			}
			// The dimension the proof states ranges over the distinct count, which
			// stays between zero and the number of input values.
			if distinct < 0 || distinct > len(tt.input) {
				t.Errorf("the distinct count %d is outside 0 <= d <= len(input)", distinct)
			}
		})
	}
}
