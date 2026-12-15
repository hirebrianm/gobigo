package analysis_test

import (
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestSpaceProvesSliceClone covers the declaration-level logical space proof for the
// slice allocation and copying pattern of documentation section 7.6. Each case is a
// valid Clone shape, and every one of them reports a conditional bound with the
// built-in shadow assumptions stated once for the whole proof.
func TestSpaceProvesSliceClone(t *testing.T) {
	tests := []struct {
		name      string
		declName  string
		decl      string
		dimension analysis.Dimension
	}{
		{
			name: "canonical", declName: "Clone",
			decl:      "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name: "renamed", declName: "Duplicate",
			decl:      "func Duplicate(xs []int) []int { result := make([]int, len(xs)); copy(result, xs); return result }",
			dimension: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
		},
		{
			name: "parameter owns n", declName: "Clone",
			decl:      "func Clone(n []int) []int { out := make([]int, len(n)); copy(out, n); return out }",
			dimension: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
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
			if space.Additional.Growth != analysis.GrowthConstant {
				t.Errorf("additional growth = %v, want constant", space.Additional.Growth)
			}
			if space.Additional.Certainty != analysis.CertaintyConditional {
				t.Errorf("additional certainty = %v, want conditional", space.Additional.Certainty)
			}
			wantCloneAssumptions(t, "additional", space.Additional.Assumptions)
			if space.Output.Growth != analysis.GrowthLinearElements {
				t.Errorf("output growth = %v, want linear elements", space.Output.Growth)
			}
			if space.Output.Expression != tt.dimension.Symbol {
				t.Errorf("output expression = %q, want %q", space.Output.Expression, tt.dimension.Symbol)
			}
			if space.Output.Certainty != analysis.CertaintyConditional {
				t.Errorf("output certainty = %v, want conditional", space.Output.Certainty)
			}
			if space.Output.Dimension != tt.dimension {
				t.Errorf("output dimension = %+v, want %+v", space.Output.Dimension, tt.dimension)
			}
			wantCloneAssumptions(t, "output", space.Output.Assumptions)
			// Cumulative allocation is the same backing store output names, stated
			// as the elements make allocates once: Θ(n) in the pure element class,
			// in the very size output states, conditional on the same two facts.
			if space.CumulativeAllocation == nil {
				t.Fatal("clone states no cumulative allocation")
			}
			allocation := *space.CumulativeAllocation
			if allocation.Growth != analysis.GrowthLinearElements {
				t.Errorf("cumulative allocation growth = %v, want linear elements", allocation.Growth)
			}
			if allocation.Expression != tt.dimension.Symbol {
				t.Errorf("cumulative allocation expression = %q, want %q", allocation.Expression, tt.dimension.Symbol)
			}
			if allocation.Certainty != analysis.CertaintyConditional {
				t.Errorf("cumulative allocation certainty = %v, want conditional", allocation.Certainty)
			}
			if allocation.Dimension != tt.dimension {
				t.Errorf("cumulative allocation dimension = %+v, want %+v", allocation.Dimension, tt.dimension)
			}
			if allocation.Dimension != space.Output.Dimension {
				t.Errorf("cumulative allocation dimension = %+v, want the output's %+v",
					allocation.Dimension, space.Output.Dimension)
			}
			wantCloneAssumptions(t, "cumulative allocation", allocation.Assumptions)
			if space.Total != nil {
				t.Error("clone states total space, want none")
			}
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			if len(space.Evidence) < 3 {
				t.Errorf("the space record carries %d evidence entries, want at least 3: %v",
					len(space.Evidence), space.Evidence)
			}
		})
	}
}

// TestSpaceCloneRefusals keeps the proof on the one shape. Each case is the canonical
// Clone with a single edit, and every one of them states no storage at all.
func TestSpaceCloneRefusals(t *testing.T) {
	tests := []struct{ name, src string }{
		{"different length source", "var other []int\nfunc Clone(values []int) []int { out:=make([]int,len(other)); copy(out,values); return out }"},
		{"self copy", "func Clone(values []int) []int { out:=make([]int,len(values)); copy(out,out); return out }"},
		{"copy into input", "func Clone(values []int) []int { out:=make([]int,len(values)); copy(values,values); return out }"},
		{"reversed copy", "func Clone(values []int) []int { out := make([]int, len(values)); copy(values, out); return out }"},
		{"extra statement", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); out = out; return out }"},
		{"second parameter", "func Clone(values []int, limit int) []int { out := make([]int, len(values)); copy(out, values); return out }"},
		{"wrong return", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return values }"},
		{"named result", "func Clone(values []int) (out []int) { out = make([]int, len(values)); copy(out, values); return }"},
		{"no len", "func Clone(values []int) []int { out := make([]int, 10); copy(out, values); return out }"},
		{"no copy", "func Clone(values []int) []int { out := make([]int, len(values)); return out }"},
		{"ill-typed", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out + \"x\" }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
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

// wantCloneAssumptions asserts one clone measure lists exactly the two shared
// assumptions the slice clone proof is conditional on, in their stated order.
func wantCloneAssumptions(t *testing.T, label string, assumptions []string) {
	t.Helper()
	want := []string{"make, len and copy resolve to the built-ins", "allocation succeeds"}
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

// TestSpaceCloneRequiresObjectIdentity keeps the proof on the one parameter and
// the one destination, matched by the checker's object and never by name. Each
// case is well typed except the two the checker refuses, and every one of them
// states no storage at all: the proof reads a different slice, or binds its
// result to the parameter itself, or spells a built-in with an ellipsis.
func TestSpaceCloneRequiresObjectIdentity(t *testing.T) {
	// illTyped marks the two cases the checker refuses outright; the rest are well
	// typed, and a false IllTyped below is what proves each refuses on identity and
	// not on a type error.
	tests := []struct {
		name     string
		src      string
		illTyped bool
	}{
		{
			name: "global in len",
			src:  "var other []int\nfunc Clone(values []int) []int { out := make([]int, len(other)); copy(out, other); return out }",
		},
		{
			name: "global in copy",
			src:  "var other []int\nfunc Clone(values []int) []int { out := make([]int, len(values)); copy(out, other); return out }",
		},
		{
			name:     "ellipsis len",
			src:      "func Clone(values []int) []int { out := make([]int, len(values...)); copy(out, values); return out }",
			illTyped: true,
		},
		{
			name:     "parameter as destination",
			src:      "func Clone(values []int) []int { values := make([]int, len(values)); copy(values, values); return values }",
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
