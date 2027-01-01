package analysis_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// slotPremise is the one condition the extra-slot member states beside the two the
// whole family shares, restated here rather than shared with the rule so a change to
// the wording fails a test.
const slotPremise = "the source length is less than MaxInt, so adding one cannot overflow"

// grow is the family's extra-slot shape over one plain []int: the destination is one
// slot longer than the source, the copy fills the first len(values) of its slots and
// the one store at that index fills the last.
const grow = "func Grow(values []int, piece int) []int { out := make([]int, len(values)+1); " +
	"copy(out, values); out[len(values)] = piece; return out }"

// growVariant restates that shape with one spelling replaced, so every variant of it
// in these tests stays the same shape and differs only where a case says it does.
func growVariant(replacements ...string) string {
	return strings.NewReplacer(replacements...).Replace(grow)
}

// growSource is that shape on its own in a package.
func growSource() string { return decl(grow) }

// TestSlotCloneStatesTheExtraSlot covers the declarations the extra-slot member
// proves: the plain int, byte and string elements, a direct value receiver over a
// defined slice type, and a parameter that already owns the name n.
//
// Reasoning: the destination holds one slot more than the source, so the copy fills
// len(values) of them and the store fills the last, which leaves a proved length and
// capacity of n+1. The record therefore counts n+1 slots with the fixed setup beside
// them, so both growing measures are the inclusive Θ(1 + symbol) the reused buffer
// proof states and the declaration earns the same bound, under the same conditional
// certainty and one further condition: the representability of the extra length,
// stated once for the bound and once for every measure. A string element still copies
// descriptors and leaves the bytes behind them shared, and a defined slice type is
// admitted by the identity the checker holds for it and not by the spelling.
func TestSlotCloneStatesTheExtraSlot(t *testing.T) {
	size := analysis.Dimension{Name: "values", Symbol: "n", Definition: "n = len(values)"}
	tests := []struct {
		name      string
		source    string
		target    string
		dimension analysis.Dimension
		unit      string
	}{
		{name: "elements", source: growSource(), target: "Grow", dimension: size, unit: "elements"},
		{
			name: "bytes", target: "Grow", dimension: size, unit: "bytes",
			source: decl(growVariant("[]int", "[]byte", "piece int", "piece byte")),
		},
		{
			name: "string descriptors", target: "Grow", dimension: size, unit: "string descriptors",
			source: decl(growVariant("[]int", "[]string", "piece int", "piece string")),
		},
		{
			name: "a defined slice receiver", target: "add", unit: "string descriptors",
			source: decl(
				"type Key []string",
				"func (k Key) add(piece string) Key { out := make(Key, len(k)+1); copy(out, k); out[len(k)] = piece; return out }"),
			dimension: analysis.Dimension{Name: "k", Symbol: "n", Definition: "n = len(k)"},
		},
		{
			name: "a parameter that owns n", target: "Grow", dimension: analysis.Dimension{
				Name: "n", Symbol: "m", Definition: "m = len(n)",
			}, unit: "elements",
			source: decl("func Grow(n []int, piece int) []int { out := make([]int, len(n)+1); " +
				"copy(out, n); out[len(n)] = piece; return out }"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.source)
			if report.IllTyped {
				t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
			}
			declaration := declarationOf(t, report, tt.target)
			if got, want := describeBound(declaration), "Θ(1 + "+tt.dimension.Symbol+")/conditional"; got != want {
				t.Errorf("%s reports %s, want %s:\n  %s", tt.target, got, want, declaration.Reason)
			}
			space := declaration.Space
			if space == nil || !space.Supported() {
				t.Fatalf("%s states no supported record:\n%s", tt.target, dumpResults(report))
			}
			if space.Additional.Growth != analysis.GrowthConstant ||
				space.Additional.Certainty != analysis.CertaintyConditional {
				t.Errorf("additional = %+v, want the conditional constant", space.Additional)
			}
			wantSlotAssumptions(t, "additional", space.Additional.Assumptions)
			if space.Total != nil {
				t.Error("the member states a total, want none")
			}
			if space.CumulativeAllocation == nil {
				t.Fatalf("the record states no cumulative allocation:\n%s", dumpResults(report))
			}
			// The destination holds symbol+1 slots, so both growing measures count
			// those slots with the fixed setup beside them. The plain member's pure
			// element class would drop that setup and understate an empty input.
			for label, measure := range map[string]analysis.Bound{
				"output":                space.Output,
				"cumulative allocation": *space.CumulativeAllocation,
			} {
				if measure.Growth != analysis.GrowthLinear ||
					measure.Expression != "1 + "+tt.dimension.Symbol ||
					measure.Dimension != tt.dimension || measure.Certainty != analysis.CertaintyConditional ||
					measure.InnerDimension != (analysis.Dimension{}) {
					t.Errorf("%s = %+v, want the conditional Θ(1 + %s) over %+v", label, measure,
						tt.dimension.Symbol, tt.dimension)
				}
				if !containsEvidence(measure.Evidence, tt.dimension.Symbol+"+1 logical") {
					t.Errorf("%s evidence does not count the %s slots: %q", label,
						tt.dimension.Symbol+"+1", measure.Evidence)
				}
				wantSlotAssumptions(t, label, measure.Assumptions)
			}
			if declaration.Time.Dimension != space.Output.Dimension ||
				declaration.Time.Growth != analysis.GrowthLinear ||
				!slices.Equal(declaration.Time.Assumptions, space.Output.Assumptions) {
				t.Errorf("the bound and the record disagree:\n%s", dumpResults(report))
			}
			// The record names the length the destination holds, the one store that
			// fills its last slot, and the figures it does not claim.
			joined := strings.Join(space.Evidence, " ")
			for _, want := range []string{
				"the " + tt.dimension.Symbol + "+1 logical result " + tt.unit + " allocated by make",
				"the destination's length and capacity are both " + tt.dimension.Symbol + "+1",
				"the one store at the index " + tt.dimension.Symbol + " writes the last",
				"an empty or nil parameter copies nothing",
				"claiming no physical heap byte",
			} {
				if !strings.Contains(joined, want) {
					t.Errorf("the record does not state %q:\n%s", want, joined)
				}
			}
			if strings.Contains(joined, "no spare element sits behind the length") {
				t.Errorf("the record claims a proved capacity the make never spelled:\n%s", joined)
			}
		})
	}
}

// wantSlotAssumptions asserts one measure of the extra-slot member lists exactly the
// two shared assumptions and the representability of the extra length, in that order.
func wantSlotAssumptions(t *testing.T, label string, assumptions []string) {
	t.Helper()
	want := []string{"make, len and copy resolve to the built-ins", "allocation succeeds", slotPremise}
	if !slices.Equal(assumptions, want) {
		t.Errorf("%s assumptions = %q, want %q", label, assumptions, want)
	}
}

// TestSlotCloneRefusals keeps the member on its one shape. Each case is the canonical
// Grow with a single edit, and every one of them states neither storage nor a time
// bound, while a healthy neighbour beside it keeps the bound its own shape earns.
//
// The refusals are the shape's own premises: a length that is not the source's length
// plus one, a store that is not at the index the length names or is not a plain
// assignment, a stored operand that is not one bare parameter of the element type, a
// source that is not the declaration's own parameter, a make that spells a capacity,
// an extra statement, a shadowed built-in, an element outside the table, an aliased
// slice, element or value, a result of another defined type, an interface or a named
// result, a pointer receiver, a variadic parameter, a generic declaration and a method
// the source declares twice over in either order.
func TestSlotCloneRefusals(t *testing.T) {
	const neighbour = "func Good(x int) int { return x + 1 }"
	tests := []struct {
		name       string
		src        string
		illTyped   bool
		duplicates int
	}{
		{
			name: "a doubled length",
			src: decl("func Grow(values []int, piece int) []int { out := make([]int, len(values)+len(values)); "+
				"copy(out, values); out[len(values)] = piece; return out }", neighbour),
		},
		{
			name: "a length of one alone",
			src:  decl("func Grow(values []int, piece int) []int { out := make([]int, 1+1); copy(out, values); out[len(values)] = piece; return out }", neighbour),
		},
		{
			name: "a plain length",
			src:  decl(growVariant("len(values)+1", "len(values)"), neighbour),
		},
		{
			name: "a capacity the make spells",
			src:  decl(growVariant("len(values)+1)", "len(values)+1, len(values)+1)"), neighbour),
		},
		{
			name: "a wrong index",
			src:  decl(growVariant("out[len(values)] =", "out[0] ="), neighbour),
		},
		{
			name: "an index over another path",
			src:  decl(growVariant("out[len(values)] =", "out[len(other)] ="), "var other []int", neighbour),
		},
		{
			name: "a store into another slice",
			src:  decl(growVariant("out[len(values)] =", "values[0] ="), neighbour),
		},
		{
			name: "a compound store",
			src:  decl(growVariant("out[len(values)] =", "out[len(values)] +="), neighbour),
		},
		{
			name: "a call on the store",
			src: decl("func widen(v int) int { return v }\n"+
				growVariant("out[len(values)] = piece", "out[len(values)] = widen(piece)"), neighbour),
		},
		{
			name: "the empty trap",
			src:  decl(growVariant("out[len(values)] = piece", "out[len(values)] = values[0]"), neighbour),
		},
		{
			name: "a package variable on the store",
			src:  decl(growVariant("out[len(values)] = piece", "out[len(values)] = spare"), "var spare int", neighbour),
		},
		{
			name: "a stored value one preceding loop builds",
			src: decl("func Grow(values []int, piece int) []int { for i := 0; i < len(values); i++ { "+
				"piece += values[i] }; "+strings.TrimPrefix(grow, "func Grow(values []int, piece int) []int { "),
				neighbour),
		},
		{
			name: "a stored value a quadratic call builds",
			src: decl("func slow(values []int) int { sum := 0; for _, x := range values { "+
				"for _, y := range values { sum += x + y } }; return sum }\n"+
				growVariant("out[len(values)] = piece", "out[len(values)] = slow(values)"), neighbour),
		},
		{
			name: "another source",
			src: decl(growVariant("len(values)", "len(other)", "copy(out, values)", "copy(out, other)"),
				"var other []int", neighbour),
		},
		{
			name: "an extra statement",
			src:  decl(growVariant("return out", "out = out; return out"), neighbour),
		},
		{
			name: "a shadowed len",
			src:  decl("func len(xs []int) int { return 0 }", grow, neighbour),
		},
		{
			name: "a shadowed copy",
			src:  decl("func copy(dst, src []int) int { return 0 }", grow, neighbour),
		},
		{
			name: "a defined element",
			src:  decl("type Word string\n"+growVariant("[]int", "[]Word", "piece int", "piece Word"), neighbour),
		},
		{
			name: "an unresolved import element",
			src: decl(`import "github.com/example/nope/nope"`,
				growVariant("[]int", "[]nope.Missing", "piece int", "piece nope.Missing"), neighbour),
		},
		{
			name:     "a local rejected alias",
			illTyped: true,
			src:      decl("type Word = Missing\n"+growVariant("[]int", "[]Word", "piece int", "piece Word"), neighbour),
		},
		{
			name: "an alias over the slice",
			src:  decl("type Plain = []int\n"+growVariant("[]int", "Plain"), neighbour),
		},
		{
			name: "an alias over the element",
			src:  decl("type Text = string\n"+growVariant("[]int", "[]Text", "piece int", "piece Text"), neighbour),
		},
		{
			name: "an alias over a defined slice",
			src: decl("type Key []string", "type A = Key",
				"func (k Key) add(piece string) Key { out := make(A, len(k)+1); "+
					"copy(out, k); out[len(k)] = piece; return out }", neighbour),
		},
		{
			name: "two defined types that only share a slice",
			src: decl("type Key []string\ntype Other []string\n"+
				"func (k Key) add(piece string) Other { out := make(Other, len(k)+1); copy(out, k); out[len(k)] = piece; return out }",
				neighbour),
		},
		{
			name: "a make of the plain spelling over a defined source",
			src: decl("type Key []string",
				"func Grow(values Key, piece string) []string { out := make([]string, len(values)+1); "+
					"copy(out, values); out[len(values)] = piece; return out }", neighbour),
		},
		{
			name: "an interface result",
			src:  decl(growVariant(") []int {", ") any {"), neighbour),
		},
		{
			name: "a named result",
			src:  decl(growVariant(") []int {", ") (out []int) {", "out := make", "out = make"), neighbour),
		},
		{
			name: "a pointer receiver",
			src: decl("type Key []string\nfunc (k *Key) add(piece string) Key { out := make(Key, len(*k)+1); "+
				"copy(out, *k); out[len(*k)] = piece; return out }", neighbour),
		},
		{
			name: "a variadic parameter",
			src:  decl(growVariant("piece int) []int", "piece int, rest ...int) []int"), neighbour),
		},
		{
			name: "a generic declaration",
			src:  decl("func Grow[T any](values []T, piece T) []T { out := make([]T, len(values)+1); copy(out, values); out[len(values)] = piece; return out }", neighbour),
		},
		{
			name: "a second declaration of the method, unlike and second",
			src: decl("type Key []string",
				"func (k Key) add(piece string) Key { out := make(Key, len(k)+1); copy(out, k); out[len(k)] = piece; return out }",
				"func (k Key) add(other string) Key { out := make(Key, len(k)+2); copy(out, k); out[len(k)] = other; return out }",
				neighbour),
			duplicates: 2,
			illTyped:   true,
		},
		{
			name: "a second declaration of the method, unlike and first",
			src: decl("type Key []string",
				"func (k Key) add(other string) Key { out := make(Key, len(k)+2); copy(out, k); out[len(k)] = other; return out }",
				"func (k Key) add(piece string) Key { out := make(Key, len(k)+1); copy(out, k); out[len(k)] = piece; return out }",
				neighbour),
			duplicates: 2,
			illTyped:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			report, _ := analyzeSource(t, tt.src)
			if report.IllTyped != tt.illTyped {
				t.Fatalf("IllTyped = %v, want %v: %v", report.IllTyped, tt.illTyped, report.TypeErrors)
			}
			found := 0
			for _, result := range report.Results {
				if result.Kind != analysis.TargetFunction {
					continue
				}
				if result.Name == "Grow" || result.Name == "add" {
					found++
					if result.Space != nil {
						t.Errorf("the %s result %q states space:\n%s", result.Kind, result.Name, dumpResults(report))
					}
					if result.Time.Supported() {
						t.Errorf("the refused shape states a bound:\n%s", dumpResults(report))
					}
					if strings.Contains(result.Reason, "builds one fresh destination") {
						t.Errorf("the refused shape states the field relation: %s", result.Reason)
					}
				}
			}
			want := 1
			if tt.duplicates != 0 {
				want = tt.duplicates
			}
			if found != want {
				t.Fatalf("the report holds %d targeted declarations, want %d:\n%s", found, want,
					dumpResults(report))
			}
			if got := describeBound(declarationOf(t, report, "Good")); got != establishedBound {
				t.Errorf("Good states %s, want %s:\n%s", got, establishedBound, dumpResults(report))
			}
		})
	}
}

// TestSlotFieldRelationStatesOnlyTheRelation covers the one shape the member reads
// over storage the declaration does not own: one direct field of one value,
// materialized one slot longer and handed back.
//
// Reasoning: the relation is the whole-declaration member's over a field, so it stays
// the family's weaker evidence. The declaration keeps its unknown and states no bound
// and no storage measure, the copy keeps its own explanation where the operation
// stands, and the reason names the length plus one, the copies and the one store that
// fills the last slot, the condition that length plus one is representable, and why
// no whole bound follows.
func TestSlotFieldRelationStatesOnlyTheRelation(t *testing.T) {
	source := decl(
		"type Path struct{ items []string }",
		"func Extend(a Path, piece string) []string { out := make([]string, len(a.items)+1); "+
			"copy(out, a.items); out[len(a.items)] = piece; return out }",
	)
	report, _ := analyzeSource(t, source)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Extend")
	for _, want := range []string{
		"assuming make, len and copy resolve to the built-ins, the allocation succeeds and the source " +
			"length is less than MaxInt, so adding one cannot overflow",
		"builds one fresh destination of len(a.items)+1 string descriptors",
		"copies len(a.items) of them out of a.items into it once",
		"stores one more element at the index len(a.items)",
		"the destination's length and capacity are both len(a.items)+1 and nothing else is written",
		"the count is one field's length, which no parameter dimension of this declaration names",
		"Extend states no bound and no storage measure from it",
	} {
		if !strings.Contains(declaration.Reason, want) {
			t.Errorf("the declaration does not state %q:\n%s", want, declaration.Reason)
		}
	}
	claimFreeOfMeasures(t, declaration)
	call := onlyResultAt(t, report, source, "copy(", analysis.TargetExpression, "")
	if !strings.Contains(call.Reason, copyPremise) {
		t.Errorf("the copy states %q, want it to keep its own explanation", call.Reason)
	}
	claimFreeOfMeasures(t, call)
}

// TestSlotFieldRelationRefusesASelectorSource keeps the field relation on direct
// fields: a source reached through a call states no relation, because the call is work
// this explanation never reads. A healthy neighbour beside it keeps the record the
// shape it does hold earns.
func TestSlotFieldRelationRefusesASelectorSource(t *testing.T) {
	source := decl(
		"type Path struct{ items []string }",
		"func (p Path) get() []string { return p.items }",
		"func Extend(a Path, piece string) []string { out := make([]string, len(a.items)+1); "+
			"copy(out, a.get()); out[len(a.items)] = piece; return out }",
		grow,
	)
	report, _ := analyzeSource(t, source)
	if report.IllTyped {
		t.Fatalf("fixture is ill typed: %v", report.TypeErrors)
	}
	declaration := declarationOf(t, report, "Extend")
	if strings.Contains(declaration.Reason, "builds one fresh destination") {
		t.Errorf("the declaration states the field relation: %s", declaration.Reason)
	}
	claimFreeOfMeasures(t, declaration)
	if neighbour := declarationOf(t, report, "Grow"); neighbour.Space == nil || !neighbour.Space.Supported() {
		t.Errorf("Grow states no record:\n%s", dumpResults(report))
	}
}

// TestSlotRecordRefusesMixedClaims keeps the validation of the record as strict as the
// shape that earned it. Each case takes the proved record of the extra-slot member and
// forges one half of its agreement — the size, the conditions of one measure, an extra
// measure or the growth class of one — and every one of them refuses to render.
func TestSlotRecordRefusesMixedClaims(t *testing.T) {
	report, _ := analyzeSource(t, growSource())
	proved := declarationOf(t, report, "Grow")
	if proved.Space == nil || !proved.Space.Supported() {
		t.Fatalf("the fixture states no supported record:\n%s", dumpResults(report))
	}
	tests := []struct {
		name  string
		spoil func(space *analysis.Space)
	}{
		{"a size of another parameter", func(space *analysis.Space) {
			space.Output.Dimension = analysis.Dimension{Name: "other", Symbol: "n", Definition: "n = len(other)"}
		}},
		{"the shared conditions alone", func(space *analysis.Space) {
			space.Output.Assumptions = []string{"make, len and copy resolve to the built-ins", "allocation succeeds"}
		}},
		{"the extra condition alone", func(space *analysis.Space) {
			space.Additional.Assumptions = []string{slotPremise}
		}},
		{"a total beside the measures", func(space *analysis.Space) {
			total := proved.Space.Output
			space.Total = &total
		}},
		{"a zero-size class", func(space *analysis.Space) {
			space.Output.Growth = analysis.GrowthConstant
			space.Output.Expression = "1"
		}},
		{"the plain member's element class", func(space *analysis.Space) {
			for _, measure := range []*analysis.Bound{&space.Output, space.CumulativeAllocation} {
				measure.Growth = analysis.GrowthLinearElements
				measure.Expression = measure.Dimension.Symbol
			}
		}},
		{"a second size inside one measure", func(space *analysis.Space) {
			space.Output.InnerDimension = proved.Space.Output.Dimension
		}},
	}
	allocation := *proved.Space.CumulativeAllocation
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The record holds its cumulative measure behind one pointer, so each case
			// spoils a copy of it and leaves the proved record untouched.
			spoiled := *proved.Space
			own := allocation
			spoiled.CumulativeAllocation = &own
			tt.spoil(&spoiled)
			if spoiled.Supported() {
				t.Errorf("the spoiled record still renders:\n%+v", spoiled)
			}
		})
	}
	if !proved.Space.Supported() {
		t.Errorf("the cases spoiled the proved record:\n%+v", *proved.Space)
	}
	if got := *proved.Space.CumulativeAllocation; got.Growth != allocation.Growth ||
		got.Expression != allocation.Expression || !slices.Equal(got.Evidence, allocation.Evidence) {
		t.Errorf("the proved record's cumulative measure = %+v, want %+v", got, allocation)
	}
}

// TestPlainRecordRefusesTheInclusiveClass keeps the two members apart in the other
// direction: the ordinary clone counts logical elements under the two shared
// conditions, and pairing those conditions with the inclusive class the extra-slot
// member states — which drops the count of one slot into a setup term the plain shape
// never proved — states nothing.
func TestPlainRecordRefusesTheInclusiveClass(t *testing.T) {
	report, _ := analyzeSource(t,
		decl("func Clone(values []int) []int { out := make([]int, len(values)); copy(out, values); return out }"))
	proved := declarationOf(t, report, "Clone")
	if proved.Space == nil || !proved.Space.Supported() {
		t.Fatalf("the fixture states no supported record:\n%s", dumpResults(report))
	}
	if proved.Space.Output.Growth != analysis.GrowthLinearElements ||
		proved.Space.Output.Expression != "n" {
		t.Fatalf("the plain record = %+v, want the conditional Θ(n) element class", proved.Space.Output)
	}
	spoiled := *proved.Space
	for _, measure := range []*analysis.Bound{&spoiled.Output, spoiled.CumulativeAllocation} {
		measure.Growth = analysis.GrowthLinear
		measure.Expression = "1 + n"
	}
	if spoiled.Supported() {
		t.Errorf("the spoiled record still renders:\n%+v", spoiled)
	}
}
