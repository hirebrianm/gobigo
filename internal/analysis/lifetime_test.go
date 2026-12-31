package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// sizeLetters are the four letters a lifetime proof can state a size in, the ones
// NestedSymbols draws from in order.
var sizeLetters = []string{"n", "m", "p", "q"}

// TestLifetimeProvesCopied covers the declaration-level allocation lifetime
// proof for the Copied reference pattern. Each case is a valid shape: the
// accumulator may be zeroed with `total := 0` or a bare `var total int`, the
// pair may be spelled in either order, the ranged parameter may be widened to
// a named slice type or an alias, and the size letters may yield to names the
// parameters already own. Every one reports three conditional measures with
// both dimensions stated.
func TestLifetimeProvesCopied(t *testing.T) {
	tests := []struct {
		name     string
		declName string
		decl     string
		outerDim analysis.Dimension
		innerDim analysis.Dimension
	}{
		{
			name:     "canonical",
			declName: "Copied",
			decl:     "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "renamed",
			declName: "Accumulate",
			decl:     "func Accumulate(xs, ys []int) int { count := 0; for range xs { buf := make([]int, len(ys)); count += copy(buf, ys) }; return count }",
			outerDim: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
			innerDim: analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"},
		},
		{
			name:     "grouped params",
			declName: "Copied",
			decl:     "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "grouped pair takes the roles in the other order",
			declName: "Copied",
			decl:     "func Copied(rounds, values []int) int { total := 0; for range values { tmp := make([]int, len(rounds)); total += copy(tmp, rounds) }; return total }",
			outerDim: analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
			innerDim: analysis.Dimension{Name: "rounds", Symbol: "m", Definition: "m = len(rounds)"},
		},
		{
			name:     "copied parameter first and ranged one boolean",
			declName: "Copied",
			decl:     "func Copied(values []int, rounds []bool) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "ranged parameter is a named slice type",
			declName: "Copied",
			decl:     "type Rounds []byte\nfunc Copied(values []int, rounds Rounds) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "ranged parameter is an alias of a boolean slice",
			declName: "Copied",
			decl:     "type Bytes = []bool\nfunc Copied(values []int, rounds Bytes) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "parameters own n and m in the other order",
			declName: "Copied",
			decl:     "func Copied(n []int, m []bool) int { total := 0; for range m { tmp := make([]int, len(n)); total += copy(tmp, n) }; return total }",
			outerDim: analysis.Dimension{Name: "m", Symbol: "p", Definition: "p = len(m)"},
			innerDim: analysis.Dimension{Name: "n", Symbol: "q", Definition: "q = len(n)"},
		},
		{
			name:     "bare var accumulator",
			declName: "Copied",
			decl:     "func Copied(rounds, values []int) int { var total int; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "bare var with the copied parameter first",
			declName: "Copied",
			decl:     "func Copied(values []int, rounds []bool) int { var total int; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "bare var with parameters that own n and m",
			declName: "Copied",
			decl:     "func Copied(n, m []int) int { var total int; for range n { tmp := make([]int, len(m)); total += copy(tmp, m) }; return total }",
			outerDim: analysis.Dimension{Name: "n", Symbol: "p", Definition: "p = len(n)"},
			innerDim: analysis.Dimension{Name: "m", Symbol: "q", Definition: "q = len(m)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.decl)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tt.declName)
			space := result.Space
			if space == nil {
				t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
			}
			if !space.Supported() {
				t.Error("the space record is not supported")
			}
			if space.Additional.Growth != analysis.GrowthConditionalBuffer {
				t.Errorf("additional growth = %v, want conditional buffer", space.Additional.Growth)
			}
			if space.Additional.Certainty != analysis.CertaintyConditional {
				t.Errorf("additional certainty = %v, want conditional", space.Additional.Certainty)
			}
			wantLifetimeAssumptions(t, "additional", space.Additional.Assumptions)
			if space.Additional.Dimension != tt.outerDim {
				t.Errorf("additional outer dimension = %+v, want %+v", space.Additional.Dimension, tt.outerDim)
			}
			if space.Additional.InnerDimension != tt.innerDim {
				t.Errorf("additional inner dimension = %+v, want %+v", space.Additional.InnerDimension, tt.innerDim)
			}
			if space.Additional.Expression != analysis.ConditionalBufferExpression(tt.outerDim.Symbol, tt.innerDim.Symbol) {
				t.Errorf("additional expression = %q, want %q",
					space.Additional.Expression,
					analysis.ConditionalBufferExpression(tt.outerDim.Symbol, tt.innerDim.Symbol))
			}
			if space.Output.Growth != analysis.GrowthConstant {
				t.Errorf("output growth = %v, want constant", space.Output.Growth)
			}
			if space.Output.Expression != "1" {
				t.Errorf("output expression = %q, want \"1\"", space.Output.Expression)
			}
			if space.Output.Certainty != analysis.CertaintyConditional {
				t.Errorf("output certainty = %v, want conditional", space.Output.Certainty)
			}
			wantLifetimeAssumptions(t, "output", space.Output.Assumptions)
			if space.CumulativeAllocation == nil {
				t.Fatal("lifetime states no cumulative allocation")
			}
			allocation := *space.CumulativeAllocation
			if allocation.Growth != analysis.GrowthProductAllocation {
				t.Errorf("cumulative allocation growth = %v, want product allocation", allocation.Growth)
			}
			if allocation.Expression != analysis.ProductAllocationExpression(tt.outerDim.Symbol, tt.innerDim.Symbol) {
				t.Errorf("cumulative allocation expression = %q, want %q",
					allocation.Expression,
					analysis.ProductAllocationExpression(tt.outerDim.Symbol, tt.innerDim.Symbol))
			}
			if allocation.Certainty != analysis.CertaintyConditional {
				t.Errorf("cumulative allocation certainty = %v, want conditional", allocation.Certainty)
			}
			if allocation.Dimension != tt.outerDim {
				t.Errorf("cumulative allocation outer dimension = %+v, want %+v", allocation.Dimension, tt.outerDim)
			}
			if allocation.InnerDimension != tt.innerDim {
				t.Errorf("cumulative allocation inner dimension = %+v, want %+v", allocation.InnerDimension, tt.innerDim)
			}
			wantLifetimeAssumptions(t, "cumulative allocation", allocation.Assumptions)
			if space.Total != nil {
				t.Error("lifetime states total space, want none")
			}
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			wantLifetimeEvidence(t, "space", space.Evidence, tt.outerDim.Symbol, tt.innerDim.Symbol)
			// ConditionalMeasure should select the working bound, not the output.
			measure := space.ConditionalMeasure()
			if measure != &space.Additional {
				t.Error("ConditionalMeasure does not select the working bound")
			}
		})
	}
}

// TestLifetimeEvidenceStatesTheProof checks the evidence a reader is shown, and
// that every clause naming a size names one of the two letters the proof assigned.
//
// Reasoning: the joint evidence is the whole of the user-visible claim, so it has
// to carry what each entry allocates, why nothing retains the buffer, when no
// buffer exists at all, and what a zero count contributes. The three measures
// carry evidence of their own as well, and each of those clauses has to be stated
// in the same letters the formulas are written in, because a clause that hardcoded
// m and n would read as a claim about the wrong quantity on a declaration whose
// parameters already own those two letters.
func TestLifetimeEvidenceStatesTheProof(t *testing.T) {
	const source = `package demo

func Copied(n, m []int) int {
	total := 0
	for range n {
		tmp := make([]int, len(m))
		total += copy(tmp, m)
	}
	return total
}
`
	report, _ := analyzeSource(t, source)
	space := declarationOf(t, report, "Copied").Space
	if space == nil || !space.Supported() {
		t.Fatalf("the declaration states no supported space:\n%s", dumpResults(report))
	}
	// The parameters own n and m, so the proof states p and q.
	wantLifetimeEvidence(t, "space", space.Evidence, "p", "q")
	wantLifetimeEvidence(t, "working", space.Additional.Evidence, "p", "q")
	wantLifetimeEvidence(t, "cumulative allocation", space.CumulativeAllocation.Evidence, "p", "q")

	// The joint evidence states the four facts, in the letters the proof assigned.
	for _, want := range []string{
		"each entry into the outer loop allocates one logical buffer of q elements",
		"the body's only reference to that buffer is as the destination of the built-in copy, and the " +
			"accumulator takes only that copy's integer result, so nothing retains it past that statement",
		"no buffer exists before the first entry, and none at all when p is zero",
		"cumulative allocation is zero if either slice is empty",
	} {
		if !slices.Contains(space.Evidence, want) {
			t.Errorf("the joint evidence lacks %q:\n%v", want, space.Evidence)
		}
	}
	// No clause claims a release or any physical behaviour, because the proof
	// establishes logical reachability and none of those.
	for _, clause := range append(append([]string{}, space.Evidence...), space.Additional.Evidence...) {
		for _, forbidden := range []string{"releases", "released", "free", "freed", "heap", "garbage", "collector"} {
			if strings.Contains(clause, forbidden) {
				t.Errorf("the evidence %q makes a physical claim with %q", clause, forbidden)
			}
		}
	}
}

// wantLifetimeEvidence asserts one evidence list is non-blank and states every
// size it names in one of the letters the proof assigned. A clause in any other
// letter would be a clause about a quantity the proof never defined.
func wantLifetimeEvidence(t *testing.T, label string, evidence []string, assigned ...string) {
	t.Helper()
	if len(evidence) == 0 {
		t.Errorf("%s carries no evidence", label)
		return
	}
	for _, entry := range evidence {
		if strings.TrimSpace(entry) == "" {
			t.Errorf("%s carries a blank evidence entry", label)
			continue
		}
		// The four letters NestedSymbols draws from are the only letters a size can
		// be written in here, so an article or any other letter is not a size.
		for _, word := range strings.Fields(entry) {
			if len(word) != 1 || !slices.Contains(sizeLetters, word) || slices.Contains(assigned, word) {
				continue
			}
			t.Errorf("%s evidence %q states the size in %q, which the proof did not assign", label, entry, word)
		}
	}
}

// TestLifetimeRefusals keeps the proof on the one shape. Each case is the
// canonical Copied with a single edit, and every one states no storage at all.
func TestLifetimeRefusals(t *testing.T) {
	tests := []struct{ name, src string }{
		{"wrong range", "func Copied(rounds, values []int) int { total := 0; for range values { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"explicit blank", "func Copied(rounds, values []int) int { total := 0; for _ = range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"overwrite count", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total = copy(tmp, values) }; return total }"},
		{"retained buffer", "var retained []int\nfunc Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values); retained = tmp }; return total }"},
		{"extra statement", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; total += 1; return total }"},
		{"wrong return", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return len(rounds) }"},
		{"return tmp", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total; _ = tmp }"},
		{"single param", "func Copied(rounds []int) int { total := 0; for range rounds { tmp := make([]int, 10); total += copy(tmp, rounds) }; return total }"},
		{"three params", "func Copied(rounds, values, extra []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"unnamed param", "func Copied([]int, []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"named result", "func Copied(rounds, values []int) (total int) { total = 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return }"},
		{"no len in make", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, 10); total += copy(tmp, values) }; return total }"},
		{"no copy", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += len(tmp) }; return total }"},
		{"string outer", "func Copied(values []int, rounds []string) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"named string outer", "type Words []string\nfunc Copied(values []int, rounds Words) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"sliced outer", "type Rows [][]int\nfunc Copied(values []int, rounds Rows) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"variadic outer", "func Copied(values []int, rounds ...int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"variadic copy", "func Copied(rounds []bool, values ...int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"copy from itself", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, tmp) }; return total }"},
		{"copy into the parameter", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(values, tmp) }; return total }"},
		{"buffer hoisted", "func Copied(rounds, values []int) int { var tmp []int; total := 0; for range rounds { tmp = make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"ill-typed", "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total + \"x\" }"},
		{"receiver", "type T int\nfunc (t T) Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"generic", "func Copied[T any](rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"initialized var", "func Copied(rounds, values []int) int { var total int = 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"grouped var", "func Copied(rounds, values []int) int { var (total int); for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"wrong accumulator object", "var total int\nfunc Copied(rounds, values []int) int { var sum int; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return sum }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			if tt.name == "ill-typed" {
				if !report.IllTyped {
					t.Fatalf("expected IllTyped for ill-typed case: %v", report.TypeErrors)
				}
			}
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// TestLifetimeRequiresObjectIdentity keeps the proof on the one parameter and
// the one destination, matched by the checker's object and never by name.
func TestLifetimeRequiresObjectIdentity(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		illTyped bool
	}{
		{
			name: "global in len",
			src:  "var other []int\nfunc Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(other)); total += copy(tmp, values) }; return total }",
		},
		{
			name: "global in copy source",
			src:  "var other []int\nfunc Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, other) }; return total }",
		},
		{
			name:     "ellipsis len",
			src:      "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values...)); total += copy(tmp, values) }; return total }",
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

// TestLifetimeSeparationFromTime keeps the space proof independent of the time
// bound. The Copied function's time is unknown because it contains a loop with
// a growing body, but its space proof is still valid.
func TestLifetimeSeparationFromTime(t *testing.T) {
	const source = `package demo

func Copied(rounds, values []int) int {
	total := 0
	for range rounds {
		tmp := make([]int, len(values))
		total += copy(tmp, values)
	}
	return total
}
`
	report, _ := analyzeSource(t, source)
	result := declarationOf(t, report, "Copied")
	if result.Space == nil {
		t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
	}
	if !result.Space.Supported() {
		t.Error("the space record is not supported")
	}
	// Time should be unknown because the loop has a growing body.
	if result.Time.Supported() {
		t.Errorf("time is supported (%s), want unknown for a loop with allocation", describeBound(result))
	}
}

// TestLifetimeSymbolsYieldToOccupiedNames checks that the two sizes are stated
// in the symbols NestedSymbols assigns, so a parameter that already owns n or m
// pushes both sizes onto the next free letters.
//
// Reasoning: the proof assigns the first two of n, m, p and q that name neither
// slice, the ranged parameter taking the earlier letter. A declaration over rounds
// and values therefore takes n and m, while one over n and m has both letters
// occupied and takes p and q.
// The declaration that owns n and m is the one that would otherwise define n as
// the length of n while the formula reads n as the slice.
func TestLifetimeSymbolsYieldToOccupiedNames(t *testing.T) {
	tests := []struct {
		name     string
		declName string
		decl     string
		outerDim analysis.Dimension
		innerDim analysis.Dimension
	}{
		{
			name:     "free letters",
			declName: "Copied",
			decl:     "func Copied(rounds, values []int) int { total := 0; for range rounds { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:     "outer parameter owns n",
			declName: "Copied",
			decl:     "func Copied(n, values []int) int { total := 0; for range n { tmp := make([]int, len(values)); total += copy(tmp, values) }; return total }",
			outerDim: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
			innerDim: analysis.Dimension{Name: "values", Symbol: "p", Definition: "p = len(values)"},
		},
		{
			name:     "inner parameter owns m",
			declName: "Copied",
			decl:     "func Copied(rounds, m []int) int { total := 0; for range rounds { tmp := make([]int, len(m)); total += copy(tmp, m) }; return total }",
			outerDim: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			innerDim: analysis.Dimension{Name: "m", Symbol: "p", Definition: "p = len(m)"},
		},
		{
			name:     "both parameters own the first two letters",
			declName: "Copied",
			decl:     "func Copied(n, m []int) int { total := 0; for range n { tmp := make([]int, len(m)); total += copy(tmp, m) }; return total }",
			outerDim: analysis.Dimension{Name: "n", Symbol: "p", Definition: "p = len(n)"},
			innerDim: analysis.Dimension{Name: "m", Symbol: "q", Definition: "q = len(m)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.decl)
			result := declarationOf(t, report, tt.declName)
			space := result.Space
			if space == nil || !space.Supported() {
				t.Fatalf("the declaration states no supported space:\n%s", dumpResults(report))
			}
			if space.Additional.Dimension != tt.outerDim {
				t.Errorf("working outer dimension = %+v, want %+v", space.Additional.Dimension, tt.outerDim)
			}
			if space.Additional.InnerDimension != tt.innerDim {
				t.Errorf("working inner dimension = %+v, want %+v", space.Additional.InnerDimension, tt.innerDim)
			}
			// Both growing measures are written in the same two letters.
			wantWorking := analysis.ConditionalBufferExpression(tt.outerDim.Symbol, tt.innerDim.Symbol)
			if space.Additional.Expression != wantWorking {
				t.Errorf("working expression = %q, want %q", space.Additional.Expression, wantWorking)
			}
			wantTotal := analysis.ProductAllocationExpression(tt.outerDim.Symbol, tt.innerDim.Symbol)
			if space.CumulativeAllocation == nil {
				t.Fatal("the declaration states no cumulative allocation")
			}
			if space.CumulativeAllocation.Expression != wantTotal {
				t.Errorf("cumulative expression = %q, want %q", space.CumulativeAllocation.Expression, wantTotal)
			}
		})
	}
}

// TestLifetimeStatesBothSizesOnBothGrowingMeasures checks that one record's two
// growing measures agree on the pair of sizes they are stated over, and on the
// formulas those sizes give. The zero-count behaviour the formulas describe is a
// property of the rendered expressions and of the model the package documents,
// not something a symbolic proof can be run at four sizes to confirm.
func TestLifetimeStatesBothSizesOnBothGrowingMeasures(t *testing.T) {
	const source = `package demo

func Copied(rounds, values []int) int {
	total := 0
	for range rounds {
		tmp := make([]int, len(values))
		total += copy(tmp, values)
	}
	return total
}
`
	report, _ := analyzeSource(t, source)
	space := declarationOf(t, report, "Copied").Space
	if space == nil || !space.Supported() {
		t.Fatalf("the declaration states no valid space:\n%s", dumpResults(report))
	}
	outer := space.Additional.Dimension
	inner := space.Additional.InnerDimension
	if outer.Name != "rounds" || inner.Name != "values" {
		t.Fatalf("the dimensions name %+v and %+v, want rounds and values", outer, inner)
	}
	if space.CumulativeAllocation == nil {
		t.Fatal("no cumulative allocation")
	}
	if space.CumulativeAllocation.Dimension != outer || space.CumulativeAllocation.InnerDimension != inner {
		t.Errorf("the cumulative measures are stated over %+v and %+v, want the working pair %+v and %+v",
			space.CumulativeAllocation.Dimension, space.CumulativeAllocation.InnerDimension, outer, inner)
	}
	if want := analysis.ConditionalBufferExpression("n", "m"); space.Additional.Expression != want {
		t.Errorf("working expression = %q, want %q", space.Additional.Expression, want)
	}
	if want := analysis.ProductAllocationExpression("n", "m"); space.CumulativeAllocation.Expression != want {
		t.Errorf("cumulative expression = %q, want %q", space.CumulativeAllocation.Expression, want)
	}
}

// TestLifetimeSupportedRefusesMalformed checks the validation gate over the
// lifetime record. Each case breaks exactly one half of the proof.
func TestLifetimeSupportedRefusesMalformed(t *testing.T) {
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"missing cumulative", func(s *analysis.Space) { s.CumulativeAllocation = nil }},
		{"with a total", func(s *analysis.Space) {
			total := analysis.Bound{
				Kind:       analysis.Theta,
				Expression: "1 + n",
				Growth:     analysis.GrowthLinear,
				Dimension:  analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
				Certainty:  analysis.CertaintyEstablished,
				Evidence:   []string{"the n input elements count once"},
			}
			s.Total = &total
		}},
		{"wrong working growth", func(s *analysis.Space) { s.Additional.Growth = analysis.GrowthLinear }},
		{"wrong cumulative expression", func(s *analysis.Space) { s.CumulativeAllocation.Expression = "m" }},
		{"wrong cumulative growth", func(s *analysis.Space) { s.CumulativeAllocation.Growth = analysis.GrowthLinearElements }},
		{"working established", func(s *analysis.Space) { s.Additional.Certainty = analysis.CertaintyEstablished }},
		{"output established", func(s *analysis.Space) { s.Output.Certainty = analysis.CertaintyEstablished }},
		{"output wrong growth", func(s *analysis.Space) { s.Output.Growth = analysis.GrowthLinear }},
		{"different allocation count source", func(s *analysis.Space) {
			s.CumulativeAllocation.Dimension = analysis.Dimension{Name: "other", Symbol: "n", Definition: "n = len(other)"}
		}},
		{"different allocation size source", func(s *analysis.Space) {
			s.CumulativeAllocation.InnerDimension = analysis.Dimension{Name: "other", Symbol: "m", Definition: "m = len(other)"}
		}},
		{"mismatched dimensions", func(s *analysis.Space) {
			s.Additional.InnerDimension = analysis.Dimension{Name: "other", Symbol: "k", Definition: "k = len(other)"}
			s.Additional.Expression = "1 + min(1, n)·k"
		}},
		{"inconsistent assumptions", func(s *analysis.Space) { s.Output.Assumptions = []string{"only one"} }},
		{"extra assumption", func(s *analysis.Space) {
			s.CumulativeAllocation.Assumptions = append(lifetimeAssumptionList(), "extra")
		}},
		{"reordered assumptions", func(s *analysis.Space) {
			s.Additional.Assumptions = []string{"allocation succeeds", "make, len and copy resolve to the built-ins"}
		}},
		{"expression disagrees", func(s *analysis.Space) { s.Additional.Expression = "1 + n·m" }},
		{"upper bound output", func(s *analysis.Space) { s.Output.Kind = analysis.BigO }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"blank joint evidence", func(s *analysis.Space) { s.Evidence = []string{" "} }},
		{"no working evidence", func(s *analysis.Space) { s.Additional.Evidence = nil }},
		{"empty scope", func(s *analysis.Space) { s.Scope = "" }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one entry into this loop" }},
		{"same dimensions", func(s *analysis.Space) {
			s.Additional.InnerDimension = s.Additional.Dimension
			s.Additional.Expression = "1 + min(1, n)·n"
			s.CumulativeAllocation.InnerDimension = s.CumulativeAllocation.Dimension
			s.CumulativeAllocation.Expression = "n·n"
		}},
	}
	coherent := lifetimeSpace()
	if !coherent.Supported() {
		t.Fatal("the coherent lifetime record reads as unsupported, so the cases below prove nothing")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := lifetimeSpace()
			tc.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// TestLifetimeSupportedRefusesForgedSizes checks the joint check over the two
// sizes, with records whose definitions and formulas are forged coherently.
//
// Reasoning: every record below states symbol = len(name) for each half and
// writes both formulas in the very symbols those definitions assign, so each is
// internally consistent and no other guard in the record can notice anything
// wrong with it. What each one gets wrong is the assignment: NestedSymbols gives
// two parameter names a specific pair of letters in a specific order, and a
// record has to use exactly that pair. Comparing the two dimensions for
// inequality would not catch the first case, which reuses one parameter name
// under two letters, and neither would checking each half alone.
func TestLifetimeSupportedRefusesForgedSizes(t *testing.T) {
	cases := []struct {
		name         string
		outer, inner analysis.Dimension
	}{
		{
			name:  "symbol disagrees with its definition",
			outer: analysis.Dimension{Name: "rounds", Symbol: "p", Definition: "n = len(rounds)"},
			inner: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:  "one parameter name under two letters",
			outer: analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
			inner: analysis.Dimension{Name: "rounds", Symbol: "m", Definition: "m = len(rounds)"},
		},
		{
			name:  "letters the pair is not assigned",
			outer: analysis.Dimension{Name: "xs", Symbol: "p", Definition: "p = len(xs)"},
			inner: analysis.Dimension{Name: "ys", Symbol: "q", Definition: "q = len(ys)"},
		},
		{
			name:  "the two letters exchanged between the names",
			outer: analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
			inner: analysis.Dimension{Name: "m", Symbol: "n", Definition: "n = len(m)"},
		},
		{
			name:  "only the first half takes its assigned letter",
			outer: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
			inner: analysis.Dimension{Name: "ys", Symbol: "p", Definition: "p = len(ys)"},
		},
		{
			name:  "only the second half takes its assigned letter",
			outer: analysis.Dimension{Name: "xs", Symbol: "p", Definition: "p = len(xs)"},
			inner: analysis.Dimension{Name: "ys", Symbol: "m", Definition: "m = len(ys)"},
		},
		{
			name:  "a letter neither name is assigned",
			outer: analysis.Dimension{Name: "xs", Symbol: "n", Definition: "n = len(xs)"},
			inner: analysis.Dimension{Name: "ys", Symbol: "d", Definition: "d = len(ys)"},
		},
		{
			name:  "the blank parameter name",
			outer: analysis.Dimension{Name: "_", Symbol: "n", Definition: "n = len(_)"},
			inner: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:  "no parameter name",
			outer: analysis.Dimension{Name: "", Symbol: "n", Definition: "n = len()"},
			inner: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
		{
			name:  "a name that is not an identifier",
			outer: analysis.Dimension{Name: "for", Symbol: "n", Definition: "n = len(for)"},
			inner: analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := lifetimeSpaceFor(tc.outer, tc.inner)
			// The forged record is coherent in every way the record's own halves
			// can be checked against each other, so the case below turns on the
			// assignment alone.
			if record.Additional.Expression != analysis.ConditionalBufferExpression(tc.outer.Symbol,
				tc.inner.Symbol) {
				t.Fatalf("the working formula is not written in the record's own symbols: %q",
					record.Additional.Expression)
			}
			if record.CumulativeAllocation.Expression != analysis.ProductAllocationExpression(tc.outer.Symbol,
				tc.inner.Symbol) {
				t.Fatalf("the allocation formula is not written in the record's own symbols: %q",
					record.CumulativeAllocation.Expression)
			}
			if record.Supported() {
				t.Errorf("the record reads as supported, want it refused: %+v", record)
			}
		})
	}
}

// lifetimeSpaceFor builds a record whose expressions use the supplied symbols.
// Tests can vary one dimension without creating an unrelated formula mismatch.
func lifetimeSpaceFor(outer, inner analysis.Dimension) analysis.Space {
	working := analysis.Bound{
		Kind:           analysis.Theta,
		Expression:     analysis.ConditionalBufferExpression(outer.Symbol, inner.Symbol),
		Growth:         analysis.GrowthConditionalBuffer,
		Dimension:      outer,
		InnerDimension: inner,
		Certainty:      analysis.CertaintyConditional,
		Evidence:       []string{"one buffer is in reach at a time"},
		Assumptions:    lifetimeAssumptionList(),
	}
	output := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1",
		Growth:      analysis.GrowthConstant,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"one fixed-width scalar returned"},
		Assumptions: lifetimeAssumptionList(),
	}
	allocation := analysis.Bound{
		Kind:           analysis.Theta,
		Expression:     analysis.ProductAllocationExpression(outer.Symbol, inner.Symbol),
		Growth:         analysis.GrowthProductAllocation,
		Dimension:      outer,
		InnerDimension: inner,
		Certainty:      analysis.CertaintyConditional,
		Evidence:       []string{"one buffer is allocated per entry"},
		Assumptions:    lifetimeAssumptionList(),
	}
	return analysis.Space{
		Additional:           working,
		Output:               output,
		CumulativeAllocation: &allocation,
		Scope:                analysis.SpaceScope,
		Evidence:             []string{"each entry allocates one logical buffer"},
	}
}

// TestLifetimeConditionalMeasureSelectsWorking checks that ConditionalMeasure
// selects the working bound for a lifetime record, not the output or the
// cumulative allocation.
func TestLifetimeConditionalMeasureSelectsWorking(t *testing.T) {
	record := lifetimeSpace()
	measure := record.ConditionalMeasure()
	if measure != &record.Additional {
		t.Error("ConditionalMeasure does not select the working bound for a lifetime record")
	}
}

// TestScratchBufferProvesReuse covers the record for the buffer bound once ahead of
// the loop, which every entry writes into again instead of binding a fresh one. Each
// case is a valid shape: the accumulator may be zeroed either way, the pair may be
// spelled in either order, and the size takes the canonical letter the copied
// parameter's own name yields to. Every one reports the three conditional measures
// over one size, and no case adds a time claim.
func TestScratchBufferProvesReuse(t *testing.T) {
	tests := []struct {
		name     string
		declName string
		decl     string
		size     analysis.Dimension
	}{
		{
			name:     "canonical",
			declName: "Reuse",
			decl:     "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }",
			size:     analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name:     "bare var accumulator",
			declName: "Reuse",
			decl:     "func Reuse(rounds, values []int) int { var total int; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }",
			size:     analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name:     "the pair takes the roles in the other order",
			declName: "Reuse",
			decl:     "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(rounds)); for range values { total += copy(tmp, rounds) }; return total }",
			size:     analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"},
		},
		{
			name:     "copied parameter first and ranged one boolean",
			declName: "Reuse",
			decl:     "func Reuse(values []int, rounds []bool) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }",
			size:     analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"},
		},
		{
			name:     "the copied parameter owns n",
			declName: "Reuse",
			decl:     "func Reuse(rounds, n []int) int { total := 0; tmp := make([]int, len(n)); for range rounds { total += copy(tmp, n) }; return total }",
			size:     analysis.Dimension{Name: "n", Symbol: "m", Definition: "m = len(n)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.decl)
			if report.IllTyped {
				t.Fatalf("invalid fixture: %v", report.TypeErrors)
			}
			result := declarationOf(t, report, tt.declName)
			if result.Time.Supported() {
				t.Errorf("the rule states a time bound: %s", describeBound(result))
			}
			space := result.Space
			if space == nil {
				t.Fatalf("the declaration states no space:\n%s", dumpResults(report))
			}
			if !space.Supported() {
				t.Error("the space record is not supported")
			}
			if space.Additional.Kind != analysis.Theta || space.Additional.Expression != "1 + "+tt.size.Symbol {
				t.Errorf("working measure = %s(%s), want Θ(1 + %s)",
					space.Additional.Kind, space.Additional.Expression, tt.size.Symbol)
			}
			if space.Additional.Growth != analysis.GrowthLinear {
				t.Errorf("working growth = %v, want linear", space.Additional.Growth)
			}
			if space.Additional.Dimension != tt.size {
				t.Errorf("working dimension = %+v, want %+v", space.Additional.Dimension, tt.size)
			}
			if space.Additional.InnerDimension != (analysis.Dimension{}) {
				t.Errorf("working measure carries a second size: %+v", space.Additional.InnerDimension)
			}
			if space.Additional.Certainty != analysis.CertaintyConditional {
				t.Errorf("working certainty = %v, want conditional", space.Additional.Certainty)
			}
			wantLifetimeAssumptions(t, "working", space.Additional.Assumptions)
			wantLifetimeEvidence(t, "working", space.Additional.Evidence, tt.size.Symbol)
			if space.Output.Growth != analysis.GrowthConstant || space.Output.Expression != "1" {
				t.Errorf("output measure = %s(%s), want Θ(1)", space.Output.Kind, space.Output.Expression)
			}
			if space.Output.Certainty != analysis.CertaintyConditional {
				t.Errorf("output certainty = %v, want conditional", space.Output.Certainty)
			}
			wantLifetimeAssumptions(t, "output", space.Output.Assumptions)
			if space.CumulativeAllocation == nil {
				t.Fatal("the declaration states no cumulative allocation")
			}
			allocation := *space.CumulativeAllocation
			if allocation.Growth != analysis.GrowthLinearElements || allocation.Expression != tt.size.Symbol {
				t.Errorf("cumulative measure = %s(%s), want Θ(%s) in the element class",
					allocation.Kind, allocation.Expression, tt.size.Symbol)
			}
			if allocation.Dimension != tt.size {
				t.Errorf("cumulative dimension = %+v, want %+v", allocation.Dimension, tt.size)
			}
			if allocation.InnerDimension != (analysis.Dimension{}) {
				t.Errorf("cumulative measure carries a second size: %+v", allocation.InnerDimension)
			}
			if allocation.Certainty != analysis.CertaintyConditional {
				t.Errorf("cumulative certainty = %v, want conditional", allocation.Certainty)
			}
			wantLifetimeAssumptions(t, "cumulative allocation", allocation.Assumptions)
			wantLifetimeEvidence(t, "cumulative allocation", allocation.Evidence, tt.size.Symbol)
			if space.Total != nil {
				t.Error("the record states total space, want none")
			}
			if space.Stack != nil {
				t.Error("the record states stack space, want none")
			}
			if space.Scope != analysis.SpaceScope {
				t.Errorf("scope = %q, want %q", space.Scope, analysis.SpaceScope)
			}
			wantLifetimeEvidence(t, "space", space.Evidence, tt.size.Symbol)
			// The working measure is the one carrying the size, so it is the one
			// every consumer reads the size and the conditions from.
			if measure := space.ConditionalMeasure(); measure != &space.Additional {
				t.Error("ConditionalMeasure does not select the working bound")
			}
		})
	}
}

// TestScratchBufferEvidenceSeparatesTheTwoEmptyCases checks the two clauses this
// record states about its two empty inputs, which are not the same case: an empty
// buffer does not mean no passes.
//
// Reasoning: the make runs before the range, so a zero iteration count still costs
// the whole buffer, while an empty buffer leaves the constant frame with no logical
// elements allocated however many passes run over it. One clause covering both
// would grant the constant frame to a call that ran no passes but still allocated
// the full buffer, so each case is asserted on its own.
func TestScratchBufferEvidenceSeparatesTheTwoEmptyCases(t *testing.T) {
	const source = `package demo

func Reuse(rounds, values []int) int {
	total := 0
	tmp := make([]int, len(values))
	for range rounds {
		total += copy(tmp, values)
	}
	return total
}
`
	report, _ := analyzeSource(t, source)
	space := declarationOf(t, report, "Reuse").Space
	if space == nil || !space.Supported() {
		t.Fatalf("the declaration states no supported space:\n%s", dumpResults(report))
	}
	for _, want := range []string{
		"the make runs before the range, so a zero iteration count still allocates the whole buffer",
		"an empty buffer leaves the fixed frame and the one returned integer, and allocates no logical elements",
	} {
		if !slices.Contains(space.Evidence, want) {
			t.Errorf("the joint evidence lacks %q:\n%v", want, space.Evidence)
		}
	}
	for _, clause := range space.Evidence {
		if strings.Contains(clause, "zero iteration count") && strings.Contains(clause, "fixed frame") {
			t.Errorf("the evidence %q merges the empty buffer and the zero count", clause)
		}
	}
}

// TestScratchBufferRefusesBorrowedBacking checks that a buffer borrowed from the
// parameter instead of made of storage of its own is refused, and that the fixture
// is well typed, so the refusal turns on the shape and not on a type error.
//
// Reasoning: `tmp := values[:]` shares the parameter's own backing, so nothing here
// allocates and the rule's destination is a fresh make of its own.
func TestScratchBufferRefusesBorrowedBacking(t *testing.T) {
	const source = "package demo\n\nfunc Reuse(rounds, values []int) int { total := 0; tmp := values[:]; for range rounds { total += copy(tmp, values) }; return total }\n"
	report, _ := analyzeSource(t, source)
	if report.IllTyped {
		t.Fatalf("invalid fixture: %v", report.TypeErrors)
	}
	if result := declarationOf(t, report, "Reuse"); result.Space != nil {
		t.Errorf("the borrowed backing states storage:\n%s", dumpResults(report))
	}
}

// TestScratchBufferRefusals keeps the rule on the one shape. Each case is the
// canonical Reuse with a single edit, and every one states no storage at all.
func TestScratchBufferRefusals(t *testing.T) {
	tests := []struct{ name, src string }{
		{"explicit blank", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for _ = range rounds { total += copy(tmp, values) }; return total }"},
		{"overwrite count", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total = copy(tmp, values) }; return total }"},
		{"empty body", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { }; return total }"},
		{"rebuilt buffer", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { tmp = make([]int, len(values)); total += copy(tmp, values) }; return total }"},
		{"extra body statement", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values); total += 1 }; return total }"},
		{"retained buffer", "var retained []int\nfunc Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values); retained = tmp }; return total }"},
		{"copy into the parameter", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(values, tmp) }; return total }"},
		{"copy from the other parameter", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, rounds) }; return total }"},
		{"range over the copied slice", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range values { total += copy(tmp, values) }; return total }"},
		{"copy from a global", "var other []int\nfunc Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, other) }; return total }"},
		{"no len in make", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, 10); for range rounds { total += copy(tmp, values) }; return total }"},
		{"buffer declared first", "func Reuse(rounds, values []int) int { tmp := make([]int, len(values)); total := 0; for range rounds { total += copy(tmp, values) }; return total }"},
		{"var buffer then assign", "func Reuse(rounds, values []int) int { var tmp []int; total := 0; tmp = make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"extra prelude statement", "func Reuse(rounds, values []int) int { total := 0; steps := 1; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"statement after the loop", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; total += 1; return total }"},
		{"wrong return", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return len(rounds) }"},
		{"buffer retained before the loop", "var retained []int\nfunc Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); retained = tmp; for range rounds { total += copy(tmp, values) }; return total }"},
		{"wrong accumulator object", "var total int\nfunc Reuse(rounds, values []int) int { var sum int; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return sum }"},
		{"single param", "func Reuse(rounds []int) int { total := 0; tmp := make([]int, len(rounds)); for range rounds { total += copy(tmp, rounds) }; return total }"},
		{"three params", "func Reuse(rounds, values, extra []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"unnamed param", "func Reuse([]int, []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"named result", "func Reuse(rounds, values []int) (total int) { total = 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return }"},
		{"receiver", "type T int\nfunc (t T) Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"generic", "func Reuse[T any](rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"ill-typed", "func Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total + \"x\" }"},
		{"shadowed len", "func len(values []int) int { return 0 }\nfunc Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
		{"shadowed copy", "func copy(dst, src []int) int { return 0 }\nfunc Reuse(rounds, values []int) int { total := 0; tmp := make([]int, len(values)); for range rounds { total += copy(tmp, values) }; return total }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+tt.src)
			if tt.name == "ill-typed" && !report.IllTyped {
				t.Fatalf("expected IllTyped for the ill-typed case: %v", report.TypeErrors)
			}
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
				}
			}
		})
	}
}

// TestScratchBufferLeavesAnIdentityReturnToTheTransferRecord checks the borrow
// near miss: a declaration that hands its own input back keeps the established
// Θ(1) time the return rules prove, and the only storage it states is the value
// transfer record — the call frame and the one copied slice descriptor, with the
// backing array staying shared — because the reused buffer rule reads a fresh
// destination of its own and claims no allocation, total or physical measure here.
func TestScratchBufferLeavesAnIdentityReturnToTheTransferRecord(t *testing.T) {
	const source = "package demo\n\nfunc Shared(values []byte) []byte { return values }\n"
	report, _ := analyzeSource(t, source)
	result := declarationOf(t, report, "Shared")
	if !result.Time.Supported() || result.Time.Growth != analysis.GrowthConstant ||
		result.Time.Certainty != analysis.CertaintyEstablished {
		t.Errorf("time = %s, want an established Θ(1)", describeBound(result))
	}
	space := result.Space
	if space == nil {
		t.Fatalf("the declaration states no storage:\n%s", dumpResults(report))
	}
	if space.Total != nil || space.Stack != nil || space.CumulativeAllocation != nil {
		t.Errorf("the identity return states a measure the transfer record does not claim: %+v", space)
	}
	joined := strings.Join(space.Evidence, " ")
	if !strings.Contains(joined, "the one slice descriptor copied into the result") ||
		!strings.Contains(joined, "stays shared and is not copied") {
		t.Errorf("the record is not the value transfer record: %s", joined)
	}
	if strings.Contains(joined, "allocat") {
		t.Errorf("the record claims something about allocation: %s", joined)
	}
}

// TestScratchBufferSupportedRefusesMalformed checks the validation gate over the
// reused buffer record. Each case breaks exactly one half of the proof, and each
// one stays internally consistent where it can, so the case turns on the guard it
// names and not on an unrelated disagreement.
func TestScratchBufferSupportedRefusesMalformed(t *testing.T) {
	other := analysis.Dimension{Name: "rounds", Symbol: "m", Definition: "m = len(rounds)"}
	cases := []struct {
		name    string
		corrupt func(*analysis.Space)
	}{
		{"missing cumulative", func(s *analysis.Space) { s.CumulativeAllocation = nil }},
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
		{"working in the conditional buffer class", func(s *analysis.Space) {
			s.Additional.Growth = analysis.GrowthConditionalBuffer
			s.Additional.Expression = "1 + min(1, n)·n"
		}},
		{"working drops the setup", func(s *analysis.Space) { s.Additional.Expression = "n" }},
		{"working expression disagrees", func(s *analysis.Space) { s.Additional.Expression = "1 + 1" }},
		{"working over another parameter", func(s *analysis.Space) {
			s.Additional.Dimension = other
			s.Additional.Expression = "1 + m"
		}},
		{"working carries a second size", func(s *analysis.Space) {
			s.Additional.InnerDimension = other
			s.Additional.Expression = "1 + n·m"
		}},
		{"working established", func(s *analysis.Space) { s.Additional.Certainty = analysis.CertaintyEstablished }},
		{"working unconditional", func(s *analysis.Space) { s.Additional.Assumptions = nil }},
		{"working assumptions reordered", func(s *analysis.Space) {
			s.Additional.Assumptions = []string{"allocation succeeds", "make, len and copy resolve to the built-ins"}
		}},
		{"no working evidence", func(s *analysis.Space) { s.Additional.Evidence = nil }},
		{"output established", func(s *analysis.Space) { s.Output.Certainty = analysis.CertaintyEstablished }},
		{"output grows", func(s *analysis.Space) {
			s.Output.Growth = analysis.GrowthLinearElements
			s.Output.Expression = "n"
			s.Output.Dimension = other
		}},
		{"output assumptions differ", func(s *analysis.Space) { s.Output.Assumptions = []string{"only one"} }},
		{"no output evidence", func(s *analysis.Space) { s.Output.Evidence = nil }},
		{"cumulative in the setup class", func(s *analysis.Space) {
			s.CumulativeAllocation.Growth = analysis.GrowthLinear
			s.CumulativeAllocation.Expression = "1 + n"
		}},
		{"cumulative adds a setup term", func(s *analysis.Space) { s.CumulativeAllocation.Expression = "1 + n" }},
		{"cumulative over another parameter", func(s *analysis.Space) {
			s.CumulativeAllocation.Dimension = other
			s.CumulativeAllocation.Expression = "m"
		}},
		{"cumulative carries a second size", func(s *analysis.Space) {
			s.CumulativeAllocation.InnerDimension = other
		}},
		{"cumulative unconditional", func(s *analysis.Space) {
			s.CumulativeAllocation.Certainty = analysis.CertaintyEstablished
			s.CumulativeAllocation.Assumptions = nil
		}},
		{"no cumulative evidence", func(s *analysis.Space) { s.CumulativeAllocation.Evidence = nil }},
		{"no joint evidence", func(s *analysis.Space) { s.Evidence = nil }},
		{"blank joint evidence", func(s *analysis.Space) { s.Evidence = []string{" "} }},
		{"empty scope", func(s *analysis.Space) { s.Scope = "" }},
		{"foreign scope", func(s *analysis.Space) { s.Scope = "one entry into this loop" }},
	}
	coherent := scratchBufferRecord()
	if !coherent.Supported() {
		t.Fatal("the coherent reused buffer record reads as unsupported, so the cases below prove nothing")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := scratchBufferRecord()
			tc.corrupt(&record)
			if record.Supported() {
				t.Error("the record reads as supported, want it refused")
			}
		})
	}
}

// TestScratchBufferSupportedRefusesForeignSizes checks the collision-safe size the
// record is allowed to state. Each case writes its formulas in the very symbols the
// record's own definitions assign, so each is coherent in every way its halves can
// be checked against each other, and what each gets wrong is the assignment alone.
func TestScratchBufferSupportedRefusesForeignSizes(t *testing.T) {
	cases := []struct {
		name string
		size analysis.Dimension
	}{
		{"a letter the parameter does not take", analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"}},
		{"a symbol that disagrees with its definition", analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values2)"}},
		{"the blank parameter name", analysis.Dimension{Name: "_", Symbol: "n", Definition: "n = len(_)"}},
		{"no parameter name", analysis.Dimension{Name: "", Symbol: "n", Definition: "n = len()"}},
		{"a name that is not an identifier", analysis.Dimension{Name: "for", Symbol: "n", Definition: "n = len(for)"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			record := scratchBufferRecordFor(tc.size)
			if record.Supported() {
				t.Errorf("the record reads as supported, want it refused: %+v", record)
			}
		})
	}
}

// scratchBufferRecordFor builds a record shaped exactly like the one the rule builds
// for the canonical Reuse pattern over the supplied size, so a case can vary one
// field without creating an unrelated formula mismatch.
func scratchBufferRecordFor(size analysis.Dimension) analysis.Space {
	working := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1 + " + size.Symbol,
		Growth:      analysis.GrowthLinear,
		Dimension:   size,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"one buffer is in reach for the whole invocation"},
		Assumptions: lifetimeAssumptionList(),
	}
	elements := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  size.Symbol,
		Growth:      analysis.GrowthLinearElements,
		Dimension:   size,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"the buffer's backing elements are allocated once"},
		Assumptions: lifetimeAssumptionList(),
	}
	output := analysis.Bound{
		Kind:        analysis.Theta,
		Expression:  "1",
		Growth:      analysis.GrowthConstant,
		Certainty:   analysis.CertaintyConditional,
		Evidence:    []string{"one fixed-width scalar returned"},
		Assumptions: lifetimeAssumptionList(),
	}
	return analysis.Space{
		Additional:           working,
		Output:               output,
		CumulativeAllocation: &elements,
		Scope:                analysis.SpaceScope,
		Evidence:             []string{"one buffer is allocated before the loop"},
	}
}

// scratchBufferRecord is the reused buffer record over the canonical size.
func scratchBufferRecord() analysis.Space {
	return scratchBufferRecordFor(analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"})
}

// lifetimeAssumptionList is the pair of assumptions every lifetime measure
// carries. A fresh slice is returned each time.
func lifetimeAssumptionList() []string {
	return []string{"make, len and copy resolve to the built-ins", "allocation succeeds"}
}

// lifetimeSpace is a record shaped exactly like the one the rules build for
// the canonical Copied pattern: a conditional Θ(1 + min(1, n)·m) working
// measure, a conditional Θ(1) output measure, and a conditional Θ(n·m)
// cumulative allocation over both dimensions, with no total.
func lifetimeSpace() analysis.Space {
	outer := analysis.Dimension{Name: "rounds", Symbol: "n", Definition: "n = len(rounds)"}
	inner := analysis.Dimension{Name: "values", Symbol: "m", Definition: "m = len(values)"}
	return lifetimeSpaceFor(outer, inner)
}

// wantLifetimeAssumptions asserts one lifetime measure lists exactly the two
// shared assumptions the lifetime proof is conditional on, in their stated
// order.
func wantLifetimeAssumptions(t *testing.T, label string, assumptions []string) {
	t.Helper()
	want := lifetimeAssumptionList()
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
