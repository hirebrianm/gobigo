package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestSpaceProvesSliceClone covers the declaration-level proof for the slice
// allocation and copying pattern of documentation section 7.6: the logical space
// record and the conditional whole-declaration time, which the one shape match
// of the family states together. Each case is a valid Clone shape, and every one
// of them reports the conditional Θ(1 + symbol) time and the three conditional
// measures in the one symbol the parameter's length takes, with the built-in
// assumptions stated once for the whole proof and the time bound and the output
// measure agreeing on that size and those conditions.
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
			// The whole-declaration time comes from the same proof: the inclusive
			// Θ(1 + symbol) of the logical per-element cost model, conditional on
			// the very two assumptions, stated in the very dimension the output
			// measure names and carrying no second size of its own.
			bound := result.Time
			if !bound.Supported() {
				t.Fatalf("the declaration states no time bound:\n%s", dumpResults(report))
			}
			if bound.Kind != analysis.Theta {
				t.Errorf("time kind = %v, want theta", bound.Kind)
			}
			if want := "1 + " + tt.dimension.Symbol; bound.Expression != want {
				t.Errorf("time expression = %q, want %q", bound.Expression, want)
			}
			if bound.Growth != analysis.GrowthLinear {
				t.Errorf("time growth = %v, want linear", bound.Growth)
			}
			if bound.Certainty != analysis.CertaintyConditional {
				t.Errorf("time certainty = %v, want conditional", bound.Certainty)
			}
			if bound.Dimension != tt.dimension {
				t.Errorf("time dimension = %+v, want %+v", bound.Dimension, tt.dimension)
			}
			if bound.Dimension != space.Output.Dimension {
				t.Errorf("time dimension = %+v, want the output measure's %+v",
					bound.Dimension, space.Output.Dimension)
			}
			if bound.InnerDimension != (analysis.Dimension{}) {
				t.Errorf("time carries a second size: %+v", bound.InnerDimension)
			}
			wantCloneAssumptions(t, "time", bound.Assumptions)
			if len(bound.Evidence) == 0 {
				t.Error("the time bound carries no evidence")
			}
		})
	}
}

// TestSpaceCloneRefusals keeps the proof on the one shape. Each case is the canonical
// Clone with a single edit, and every one of them states neither storage nor a time
// bound: the time rule reads the very shape match the storage rule does, so a shape
// the family refuses states nothing on the declaration.
//
// The last rows are the family's own near misses: a capacity the source does not prove
// equal to the length, a length that is not the source's length at all, a variadic
// parameter, and an element the family does not admit.
func TestSpaceCloneRefusals(t *testing.T) {
	tests := []struct{ name, src string }{
		{"different length source", "var other []int\nfunc Clone(values []int) []int { out:=make([]int,len(other)); copy(out,values); return out }"},
		{"self copy", "func Clone(values []int) []int { out:=make([]int,len(values)); copy(out,out); return out }"},
		{"copy into input", "func Clone(values []int) []int { out:=make([]int,len(values)); copy(values,values); return out }"},
		{"reversed copy", "func Clone(values []int) []int { out := make([]int, len(values)); copy(values, out); return out }"},
		{"aliased type", "type Ints = []int\nfunc Clone(values Ints) Ints { out := make(Ints, len(values)); copy(out, values); return out }"},
		{"mutation after copy", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); out[0] = 1; return out }"},
		{"extra statement", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); out = out; return out }"},
		{"second parameter", "func Clone(values []int, limit int) []int { out := make([]int, len(values)); copy(out, values); return out }"},
		{"wrong return", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return values }"},
		{"named result", "func Clone(values []int) (out []int) { out = make([]int, len(values)); copy(out, values); return }"},
		{"no len", "func Clone(values []int) []int { out := make([]int, 10); copy(out, values); return out }"},
		{"no copy", "func Clone(values []int) []int { out := make([]int, len(values)); return out }"},
		{"ill-typed", "func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out + \"x\" }"},
		{"capacity from cap", "func Clone(values []int) []int { out := make([]int, len(values), cap(values)); copy(out, values); return out }"},
		{"longer capacity", "func Clone(values []int) []int { out := make([]int, len(values), 2*len(values)); copy(out, values); return out }"},
		{"length plus one", "func Clone(values []int) []int { out := make([]int, len(values)+1); copy(out, values); return out }"},
		{"doubled length", "func Clone(values []int) []int { out := make([]int, len(values)+len(values)); copy(out, values); return out }"},
		{"variadic parameter", "func Clone(values ...int) []int { out := make([]int, len(values)); copy(out, values); return out }"},
		{"named element", "type Word string\nfunc Clone(values []Word) []Word { out := make([]Word, len(values)); copy(out, values); return out }"},
		{"unadmitted element", "func Clone(values []uint8) []uint8 { out := make([]uint8, len(values)); copy(out, values); return out }"},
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
				if result.Kind == analysis.TargetFunction && result.Name == "Clone" && result.Time.Supported() {
					t.Errorf("the refused shape states a time bound:\n%s", dumpResults(report))
				}
			}
		})
	}
}

// TestCloneFamilyStatesTheElementAndTheCapacity covers what the family proves beside
// the canonical []int case: the same three conditional measures and the same
// conditional Θ(1 + symbol) time over a plain []byte, a plain []string and a make that
// spells the capacity out as the same length call, each worded in the unit the
// destination's own element fixes.
//
// Reasoning: the element decides what one counted element holds, so the record counts
// bytes, string descriptors or fixed-width elements and says which. A string element is
// one descriptor, so the bytes behind it stay shared with the source and are counted
// nowhere. A make with a third argument proves the capacity equals the length only when
// that argument is the same length call, and only then does the record name a proved
// capacity. Every case keeps the constant setup an empty or nil parameter still pays,
// the two linear measures over the one size, no total, and the disclaimer that the
// figures are logical and claim no physical byte.
func TestCloneFamilyStatesTheElementAndTheCapacity(t *testing.T) {
	tests := []struct {
		name      string
		decl      string
		dimension analysis.Dimension
		unit      string
		capacity  bool
	}{
		{
			name:      "bytes",
			decl:      "func Clone(values []byte) []byte { out := make([]byte, len(values)); copy(out, values); return out }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
			unit:      "bytes",
		},
		{
			name:      "string descriptors",
			decl:      "func Clone(values []string) []string { out := make([]string, len(values)); copy(out, values); return out }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
			unit:      "string descriptors",
		},
		{
			name:      "a proved capacity",
			decl:      "func Clone(values []int) []int { out := make([]int, len(values), len(values)); copy(out, values); return out }",
			dimension: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
			unit:      "elements", capacity: true,
		},
		{
			name: "an empty parameter",
			// The parameter owns the name n, so the size takes the next symbol the
			// closed set offers and the definition names the same quantity.
			decl:      "func Clone(n []byte) []byte { out := make([]byte, len(n)); copy(out, n); return out }",
			dimension: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
			unit:      "bytes",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.decl)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			clone := declarationOf(t, report, "Clone")
			if got, want := describeBound(clone), "Θ(1 + "+tt.dimension.Symbol+")/conditional"; got != want {
				t.Errorf("Clone reports %s, want %s:\n  %s", got, want, clone.Reason)
			}
			space := clone.Space
			if space == nil || !space.Supported() {
				t.Fatalf("Clone states no supported record:\n%s", dumpResults(report))
			}
			if space.Additional.Growth != analysis.GrowthConstant ||
				space.Additional.Certainty != analysis.CertaintyConditional {
				t.Errorf("additional = %+v, want the conditional constant", space.Additional)
			}
			// The record states the allocation the returned result retains, so it is
			// read beside the output measure and never dereferenced before it exists.
			if space.CumulativeAllocation == nil {
				t.Fatalf("the record states no cumulative allocation:\n%s", dumpResults(report))
			}
			for label, measure := range map[string]analysis.Bound{
				"output":                space.Output,
				"cumulative allocation": *space.CumulativeAllocation,
			} {
				if measure.Growth != analysis.GrowthLinearElements || measure.Expression != tt.dimension.Symbol ||
					measure.Dimension != tt.dimension || measure.Certainty != analysis.CertaintyConditional {
					t.Errorf("%s = %+v, want the conditional Θ(%s) over %+v", label, measure,
						tt.dimension.Symbol, tt.dimension)
				}
				if !containsEvidence(measure.Evidence, "logical result "+tt.unit) &&
					!containsEvidence(measure.Evidence, "logical backing "+tt.unit) {
					t.Errorf("%s carries no evidence in the element's unit: %v", label, measure.Evidence)
				}
				wantCloneAssumptions(t, label, measure.Assumptions)
			}
			if space.CumulativeAllocation.Dimension != space.Output.Dimension {
				t.Errorf("cumulative allocation states %+v, want the output's %+v",
					space.CumulativeAllocation.Dimension, space.Output.Dimension)
			}
			if space.Total != nil {
				t.Error("the family states a total, want none")
			}
			// The record names the element it counted, the two figures the shape proves
			// and the three it does not claim, and it names the proved capacity only
			// where the make proved one.
			joined := strings.Join(space.Evidence, " ")
			for _, want := range []string{
				"the " + tt.dimension.Symbol + " logical result " + tt.unit + " allocated by make",
				"the destination's length and capacity are both " + tt.dimension.Symbol,
				"an empty or nil parameter copies nothing and still pays the constant frame",
				"claiming no physical heap byte",
			} {
				if !strings.Contains(joined, want) {
					t.Errorf("the record does not state %q:\n%s", want, joined)
				}
			}
			if got, want := strings.Contains(joined, "no spare element sits behind the length"), tt.capacity; got != want {
				t.Errorf("the record states a proved capacity = %v, want %v:\n%s", got, want, joined)
			}
			if got, want := strings.Contains(joined, "stay shared with the source"), tt.unit == "string descriptors"; got != want {
				t.Errorf("the record states the shared bytes = %v, want %v:\n%s", got, want, joined)
			}
			// The time bound states the same shape in the same unit, and the two records
			// agree on the one size and the one set of conditions.
			if clone.Time.Dimension != space.Output.Dimension ||
				!slices.Equal(clone.Time.Assumptions, space.Output.Assumptions) {
				t.Errorf("the time bound and the record disagree:\n%s", dumpResults(report))
			}
			if !containsEvidence(clone.Time.Evidence, "destination of "+tt.dimension.Symbol+" "+tt.unit+", one copy") {
				t.Errorf("the time bound does not name the element:\n%v", clone.Time.Evidence)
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
// states neither storage nor a time bound: the proof reads a different slice, or
// binds its result to the parameter itself, or spells a built-in with an
// ellipsis.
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
				if result.Kind == analysis.TargetFunction && result.Name == "Clone" && result.Time.Supported() {
					t.Errorf("the refused shape states a time bound:\n%s", dumpResults(report))
				}
			}
		})
	}
}

// TestCloneContrastsTheIdentityTransfer pins the M34 contrast the two records make
// at a nonnil zero-length slice with capacity: the Identity transfer shares the
// input's backing array, claims no allocation measure at all and names no element
// count, so the shared backing can remain live even at zero length; the fresh
// Clone copies zero elements into a destination of its own, and its record states
// the zero-length figures of one fresh allocation — Θ(n) output and cumulative
// allocation over the length alone — without ever naming the input's capacity.
// The two records agree on nothing but the invocation they are measured over, and
// the clone's time bound and storage record state the one size and the one set of
// conditions the consumers require to match.
func TestCloneContrastsTheIdentityTransfer(t *testing.T) {
	src := decl(
		"func Identity(d []int) []int { return d }",
		"func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out }",
	)
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	identity := declarationOf(t, report, "Identity")
	clone := declarationOf(t, report, "Clone")
	// The transfer is the established descriptor copy: one frame and one shared
	// descriptor, no cumulative measure and no size at all.
	if got := describeBound(identity); got != establishedBound {
		t.Errorf("Identity: bound = %s, want %s\n  reason: %s", got, establishedBound, identity.Reason)
	}
	if identity.Space == nil || !identity.Space.Supported() {
		t.Fatalf("Identity states no supported record:\n%s", dumpResults(report))
	}
	if identity.Space.CumulativeAllocation != nil {
		t.Errorf("the transfer claims a cumulative allocation measure: %+v", identity.Space)
	}
	if !strings.Contains(strings.Join(identity.Space.Evidence, " "), "stays shared") {
		t.Errorf("the transfer record does not name the shared backing:\n%s", strings.Join(identity.Space.Evidence, "\n"))
	}
	// The clone is the conditional whole-declaration bound of the logical
	// per-element cost model, beside the fresh-allocation record over the length
	// alone: capacity never enters either measure.
	if got := describeBound(clone); got != "Θ(1 + n)/conditional" {
		t.Errorf("Clone: bound = %s, want Θ(1 + n)/conditional\n  reason: %s", got, clone.Reason)
	}
	if clone.Space == nil || clone.Space.CumulativeAllocation == nil {
		t.Fatalf("Clone states no allocation record:\n%s", dumpResults(report))
	}
	want := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	if clone.Space.Output.Dimension != want || clone.Space.CumulativeAllocation.Dimension != want {
		t.Errorf("the clone measures state %+v and %+v, want %+v on both",
			clone.Space.Output.Dimension, clone.Space.CumulativeAllocation.Dimension, want)
	}
	if clone.Space.Additional.Growth != analysis.GrowthConstant ||
		clone.Space.Output.Growth != analysis.GrowthLinearElements {
		t.Errorf("the clone record states %+v and %+v, want the constant and the linear-element classes",
			clone.Space.Additional, clone.Space.Output)
	}
	// The time bound and the record state one size and one set of conditions, so
	// the annotation states each once and the budget stays conditional.
	if clone.Time.Dimension != clone.Space.Output.Dimension {
		t.Errorf("time size = %+v, want the record's %+v", clone.Time.Dimension, clone.Space.Output.Dimension)
	}
	if !slices.Equal(clone.Time.Assumptions, clone.Space.Output.Assumptions) {
		t.Errorf("time conditions = %q, want the record's %q",
			clone.Time.Assumptions, clone.Space.Output.Assumptions)
	}
}

// TestCloneLeavesStatementJudgmentsIndependent pins that the whole-declaration
// bound composes nothing below it: the make and copy statements keep their own
// unknown outcomes, the return keeps the variable return's own Θ(1), and no
// statement or expression of the body gains a bound from the declaration.
func TestCloneLeavesStatementJudgmentsIndependent(t *testing.T) {
	const src = "package demo\n\nfunc Clone(values []int) []int {\n\tout := make([]int, len(values))\n\tcopy(out, values)\n\treturn out\n}\n"
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	for _, anchor := range []string{"out := make([]int, len(values))", "copy(out, values)"} {
		if statement := wantResult(t, report, src, analysis.TargetStatement, anchor); statement.Time.Supported() {
			t.Errorf("the %q statement gained a bound from the declaration:\n%s", anchor, dumpResults(report))
		}
	}
	returned := wantResult(t, report, src, analysis.TargetStatement, "return out")
	if got := describeBound(returned); got != establishedBound {
		t.Errorf("the return statement states %s, want its own %s\n  reason: %s",
			got, establishedBound, returned.Reason)
	}
	if returned.Space != nil {
		t.Errorf("the return statement carries a storage measure: %+v", returned.Space)
	}
}
