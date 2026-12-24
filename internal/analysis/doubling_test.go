package analysis_test

import (
	"math"
	"math/bits"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
	"github.com/hirebrianm/gobigo/internal/source"
	"github.com/hirebrianm/gobigo/internal/syntax"
)

// TestDoublingLoopsRemainUnknown guards doubling loops against unsound
// logarithmic claims: each fixture below can overflow for n = MaxInt, the input
// a Θ(log n) claim must also cover, so the honest time bound is unknown for the
// loop and its enclosing declaration, with no exact halving, trip, or cumulative
// counts.
//
// Boundary math: on a 64-bit int, MaxInt = 2^63 − 1. Starting at p = 1, each
// fixture doubles to p = 2^62, which every guard here still accepts — the
// halved guard p <= n/2+1 reads p <= 2^62 because (2^63 − 1)/2 + 1 = 2^62.
// The next doubling, p *= 2 or p <<= 1 (which wrap identically), overflows
// to MinInt = −2^63, whose guard also holds; the next wrap gives 0, where
// 0 * 2 stays 0 while every guard still holds, so the loop is stuck at 0 and
// never terminates; the fixtures are type-checked but never executed.
func TestDoublingLoopsRemainUnknown(t *testing.T) {
	cases := []struct {
		name   string
		guard  string
		update string
	}{
		{
			name:   "exclusive guard, multiplication",
			guard:  "p < n",
			update: "p *= 2",
		},
		{
			name:   "inclusive guard, multiplication",
			guard:  "p <= n",
			update: "p *= 2",
		},
		{
			name:   "exclusive guard, left shift",
			guard:  "p < n",
			update: "p <<= 1",
		},
		{
			name:   "halved inclusive guard, multiplication",
			guard:  "p <= n/2+1",
			update: "p *= 2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "package demo\n\nfunc Next(n int) int {\n\tp := 1\n\tfor " + tc.guard +
				" {\n\t\t" + tc.update + "\n\t}\n\treturn p\n}\n"
			anchor := "for " + tc.guard + " {"
			report, _ := analyzeSource(t, src)

			declaration := onlyFunction(t, report)
			loop := findResult(t, report, src, analysis.TargetStatement, anchor)
			if loop == nil {
				t.Fatalf("the loop %q carries no statement result:\n%s", anchor, dumpResults(report))
			}

			for _, target := range []struct {
				label  string
				result analysis.Result
			}{
				{"declaration", *declaration},
				{"loop", *loop},
			} {
				if target.result.Time.Supported() || target.result.Time.Kind != analysis.Unknown {
					t.Errorf("%s: bound = %s, want unknown\n  reason: %s",
						target.label, describeBound(target.result), target.result.Reason)
				}
				if target.result.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("%s: growth = %v, want no logarithmic class", target.label, target.result.Time.Growth)
				}
				if target.result.Trips != nil {
					t.Errorf("%s: carries an exact trip count %+v", target.label, *target.result.Trips)
				}
				if target.result.Halving != nil {
					t.Errorf("%s: carries an exact halving fact %+v", target.label, *target.result.Halving)
				}
				if target.result.Cumulative != nil {
					t.Errorf("%s: carries cumulative counts %+v", target.label, *target.result.Cumulative)
				}
				if target.result.Space != nil {
					t.Errorf("%s: carries a storage record %+v the proof never establishes",
						target.label, *target.result.Space)
				}
			}

			// No result anywhere in the report may claim a logarithmic bound,
			// however the fixture is otherwise classified.
			for _, result := range report.Results {
				if result.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("the report claims a logarithmic bound at line %d: %s",
						result.Target.Range.Start.Line, result.Reason)
				}
			}
		})
	}
}

// The safe doubling shape and then every near miss the rule refuses. Each fixture is
// one line, and the guards and updates that overflow are the ones the test above keeps
// unknown: this rule proves the halved guard alone.
const doublingFile = `package demo

type Rank int

var other, seeded int

const one = 1

const two = 2

func FloorPower(n int) int { p := 1; for p <= n/2 { p *= 2 }; return p }
func HalvedGuard(n int) int { p := 1; for n/2 >= p { p *= 2 }; return p }
func SpelledProduct(n int) int { p := 1; for p <= n/2 { p = p * 2 }; return p }
func Shifted(n int) int { p := 1; for p <= n/2 { p <<= 1 }; return p }
func ShiftSpelled(n int) int { p := 1; for p <= n/2 { p = p << 1 }; return p }
func Renamed(limit int) int { product := 1; for product <= limit/2 { product *= 2 }; return product }
func ShiftRenamed(limit int) int { product := 1; for limit/2 >= product { product = product << 1 }; return product }
func OwnsN(N int) int { p := 1; for p <= N/2 { p *= 2 }; return p }
func ProductM(n int) int { m := 1; for m <= n/2 { m *= 2 }; return m }

func StrictGuard(n int) int { p := 1; for p < n/2 { p *= 2 }; return p }
func ReversedGuard(n int) int { p := 1; for n/2 <= p { p *= 2 }; return p }
func ForeignGuard(n int) int { p := 1; for p <= other/2 { p *= 2 }; return p }
func NamedDivisor(n int) int { p := 1; for p <= n/two { p *= 2 }; return p }
func OtherDivisor(n int) int { p := 1; for p <= n/3 { p *= 2 }; return p }
func NestedDivisor(n int) int { p := 1; for p <= n/2/2 { p *= 2 }; return p }
func WholeGuard(n int) int { p := 1; for p <= n { p *= 2 }; return p }
func PlusOneGuard(n int) int { p := 1; for p <= n/2+1 { p *= 2 }; return p }
func GuardedParameter(n int) int { p := 1; for n <= p { p *= 2 }; return p }
func ParenGuard(n int) int { p := 1; for (p) <= n/2 { p *= 2 }; return p }
func ShadowedGuard(n int) int { limit := n; p := 1; for p <= limit/2 { p *= 2 }; return p }
func StrictAndAdd(n int) int { p := 1; for p <= n/2+1 { p <<= 1 }; return p }

func AddUpdate(n int) int { p := 1; for p <= n/2 { p += 2 }; return p }
func ThreeUpdate(n int) int { p := 1; for p <= n/2 { p *= 3 }; return p }
func ShiftTwo(n int) int { p := 1; for p <= n/2 { p <<= 2 }; return p }
func NamedFactor(n int) int { p := 1; for p <= n/2 { p = p * two }; return p }
func SpelledAdd(n int) int { p := 1; for p <= n/2 { p = p + 2 }; return p }
func SpelledSource(n int) int { p := 1; for p <= n/2 { p = n * 2 }; return p }
func SpelledShiftSource(n int) int { p := 1; for p <= n/2 { p = other << 1 }; return p }
func OtherTarget(n int) int { p := 1; for p <= n/2 { other *= 2 }; return p }
func ExtraLoopWork(n int) int { p := 1; for p <= n/2 { p *= 2; p++ }; return p }
func MutatedParameter(n int) int { p := 1; for p <= n/2 { n = p; p *= 2 }; return p }
func ExtraBodyStatement(n int) int { p := 1; for p <= n/2 { p *= 2 }; p++; return p }
func ExtraSetupStatement(n int) int { p := 1; other = 0; for p <= n/2 { p *= 2 }; return p }

func SeededTwo(n int) int { p := 2; for p <= n/2 { p *= 2 }; return p }
func SeededName(n int) int { p := one; for p <= n/2 { p *= 2 }; return p }
func SeededPair(n int) int { p, _ := 1, 2; for p <= n/2 { p *= 2 }; return p }
func SeededGlobal(n int) int { seeded = 1; for seeded <= n/2 { seeded *= 2 }; return seeded }
func WrongReturn(n int) int { p := 1; for p <= n/2 { p *= 2 }; return n }
func LoopHeader(n int) int { p := 1; for i := 0; p <= n/2; i++ { p *= 2 }; return p }
func OwnsSize(n int) int { N := 1; for N <= n/2 { N *= 2 }; return N }

func TwoParams(n int, m int) int { p := 1; for p <= n/2 { p *= 2 }; return p }
func WidthMismatch(n int64) int { p := int64(1); for p <= n/2 { p *= 2 }; return int(p) }
func NamedResult(n int) (value int) { p := 1; for p <= n/2 { p *= 2 }; return p }
func (r Rank) Receiver(n int) int { p := 1; for p <= n/2 { p *= 2 }; return p }
`

// The proved shape states one size in both scopes and claims no fact this proof does not
// establish. The symbol is N unless the parameter owns that name, and only the symbol
// itself collides with a local: a product named m is still proved under N, while one
// named N is not. The declaration also carries the constant storage record the same
// verified shape proves; the loop statement carries no storage measure.
func TestSafeDoublingIsLogarithmicInBothScopes(t *testing.T) {
	report, _ := analyzeSource(t, doublingFile)
	if report.IllTyped {
		t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
	}
	for _, want := range []struct{ declaration, loop, symbol, definition string }{
		{"func FloorPower", "for p <= n/2 { p *= 2 }", "N", "N = max(1, n)"},
		{"func HalvedGuard", "for n/2 >= p { p *= 2 }", "N", "N = max(1, n)"},
		{"func SpelledProduct", "for p <= n/2 { p = p * 2 }", "N", "N = max(1, n)"},
		{"func Shifted", "for p <= n/2 { p <<= 1 }", "N", "N = max(1, n)"},
		{"func ShiftSpelled", "for p <= n/2 { p = p << 1 }", "N", "N = max(1, n)"},
		{"func Renamed", "for product <= limit/2 { product *= 2 }", "N", "N = max(1, limit)"},
		{"func ShiftRenamed", "for limit/2 >= product { product = product << 1 }", "N",
			"N = max(1, limit)"},
		{"func OwnsN", "for p <= N/2 { p *= 2 }", "M", "M = max(1, N)"},
		{"func ProductM", "for m <= n/2 { m *= 2 }", "N", "N = max(1, n)"},
	} {
		declaration := findResult(t, report, doublingFile, analysis.TargetFunction, want.declaration)
		loop := findResult(t, report, doublingFile, analysis.TargetStatement, want.loop)
		if declaration == nil || loop == nil {
			t.Fatalf("%s: no declaration or loop result", want.declaration)
		}
		if declaration.Time.Dimension != loop.Time.Dimension {
			t.Errorf("%s: the two scopes state different sizes", want.declaration)
		}
		for name, result := range map[string]*analysis.Result{"declaration": declaration, "loop": loop} {
			if got := describeBound(*result); got != "Θ(1 + log₂ "+want.symbol+")/established" {
				t.Errorf("%s %s: bound = %s, want an established logarithmic bound\n  reason: %s",
					want.declaration, name, got, result.Reason)
			}
			if got := result.Time.Dimension.Definition; got != want.definition {
				t.Errorf("%s %s: definition = %q, want %q", want.declaration, name, got, want.definition)
			}
			if result.Time.Growth != analysis.GrowthLogarithmic ||
				result.Time.Certainty != analysis.CertaintyEstablished ||
				len(result.Time.Assumptions) != 0 || len(result.Time.Evidence) == 0 {
				t.Errorf("%s %s: growth %v, certainty %v, assumptions %v, evidence %d",
					want.declaration, name, result.Time.Growth, result.Time.Certainty,
					result.Time.Assumptions, len(result.Time.Evidence))
			}
			// The declaration's one expected fact is its storage record; every other
			// fact this proof does not establish is refused in both scopes.
			withoutSpace := *result
			withoutSpace.Space = nil
			if carriesAForeignFact(withoutSpace) {
				t.Errorf("%s %s: carries a fact this proof does not establish: halving=%v trips=%v "+
					"cumulative=%v",
					want.declaration, name, result.Halving, result.Trips, result.Cumulative)
			}
			if name == "declaration" {
				requireLoopReuseSpace(t, want.declaration, result.Space,
					"reuses that same fixed-width int local in place")
			} else if result.Space != nil {
				t.Errorf("%s loop: carries a storage record %+v the proof attaches to the declaration alone",
					want.declaration, *result.Space)
			}
		}
		// Only the invocation accounts for the setup and the return.
		if len(declaration.Time.Evidence) <= len(loop.Time.Evidence) {
			t.Errorf("%s: the declaration does not separately account for setup and return",
				want.declaration)
		}
	}
}

// requireLoopReuseSpace states the declaration-only storage record every proved loop
// shape that updates its locals in place must carry: one supported record over the one
// invocation, both measures an established unconditional Θ(1) with evidence of their
// own, joint evidence naming the two shared storage facts and the in-place reuse the rule
// states, no conditional measure, and no total, stack or allocation claim that proof does
// not make. reuse is the substring naming that in-place reuse, which each rule words for
// the locals its own loop updates.
func requireLoopReuseSpace(t *testing.T, declaration string, space *analysis.Space, reuse string) {
	t.Helper()
	if space == nil {
		t.Fatalf("%s: the declaration states no storage record", declaration)
	}
	if !space.Supported() {
		t.Errorf("%s: the storage record is not supported: %+v", declaration, *space)
	}
	if space.Scope != analysis.SpaceScope {
		t.Errorf("%s: scope = %q, want %q", declaration, space.Scope, analysis.SpaceScope)
	}
	if space.Total != nil || space.Stack != nil || space.CumulativeAllocation != nil {
		t.Errorf("%s: claims storage this proof does not establish: total=%v stack=%v allocation=%v",
			declaration, space.Total, space.Stack, space.CumulativeAllocation)
	}
	if space.ConditionalMeasure() != nil {
		t.Errorf("%s: the storage record carries a conditional measure", declaration)
	}
	for label, measure := range map[string]analysis.Bound{
		"additional space": space.Additional,
		"output space":     space.Output,
	} {
		if measure.Kind != analysis.Theta || measure.Expression != "1" ||
			measure.Growth != analysis.GrowthConstant {
			t.Errorf("%s %s: bound = %s(%s)/%v, want an established Θ(1)",
				declaration, label, measure.Kind, measure.Expression, measure.Growth)
		}
		if measure.Certainty != analysis.CertaintyEstablished || len(measure.Assumptions) != 0 {
			t.Errorf("%s %s: certainty = %v, assumptions = %v, want established and unconditional",
				declaration, label, measure.Certainty, measure.Assumptions)
		}
		if len(measure.Evidence) == 0 {
			t.Errorf("%s %s: carries no evidence of its own", declaration, label)
		}
	}
	if additional := strings.Join(space.Additional.Evidence, "\n"); !strings.Contains(additional, "call frame") {
		t.Errorf("%s: the additional-space evidence never names the call frame: %q", declaration, additional)
	}
	if output := strings.Join(space.Output.Evidence, "\n"); !strings.Contains(output, "returned") {
		t.Errorf("%s: the output-space evidence never names the returned value: %q", declaration, output)
	}
	// The joint evidence carries the rule's own fact beside the two the shared records
	// name: every pass updates the locals the shape names in place, so the passes add
	// no storage.
	joined := strings.Join(space.Evidence, "\n")
	if !strings.Contains(joined, reuse) {
		t.Errorf("%s: the joint storage evidence never names the in-place reuse: %q", declaration, joined)
	}
}

// The evidence has to name the operation the source carries, so a left shift is never
// described as a multiplication and the reverse.
func TestSafeDoublingEvidenceNamesTheOperations(t *testing.T) {
	report, _ := analyzeSource(t, doublingFile)
	check := func(anchor string, result *analysis.Result, shifted bool) {
		t.Helper()
		if result == nil {
			t.Fatalf("no result for %q", anchor)
		}
		evidence := strings.Join(result.Time.Evidence, "\n")
		for _, named := range []string{"guard", "fresh local", "cannot overflow", "constant time"} {
			if !strings.Contains(evidence, named) {
				t.Errorf("%s: evidence never names %q", anchor, named)
			}
		}
		if shifted {
			if !strings.Contains(evidence, "left shift") || strings.Contains(evidence, "multiplying") {
				t.Errorf("%s: evidence does not name the left shift the source performs", anchor)
			}
			return
		}
		if !strings.Contains(evidence, "multiplying") || strings.Contains(evidence, "left shift") {
			t.Errorf("%s: evidence does not name the multiplication the source performs", anchor)
		}
	}
	for _, pair := range [][2]string{
		{"func FloorPower", "for p <= n/2 { p *= 2 }"},
		{"func HalvedGuard", "for n/2 >= p { p *= 2 }"},
		{"func SpelledProduct", "for p <= n/2 { p = p * 2 }"},
		{"func Renamed", "for product <= limit/2 { product *= 2 }"},
		{"func ProductM", "for m <= n/2 { m *= 2 }"},
	} {
		check(pair[0], findResult(t, report, doublingFile, analysis.TargetFunction, pair[0]), false)
		check(pair[1], findResult(t, report, doublingFile, analysis.TargetStatement, pair[1]), false)
	}
	for _, pair := range [][2]string{
		{"func Shifted", "for p <= n/2 { p <<= 1 }"},
		{"func ShiftSpelled", "for p <= n/2 { p = p << 1 }"},
		{"func ShiftRenamed", "for limit/2 >= product { product = product << 1 }"},
	} {
		check(pair[0], findResult(t, report, doublingFile, analysis.TargetFunction, pair[0]), true)
		check(pair[1], findResult(t, report, doublingFile, analysis.TargetStatement, pair[1]), true)
	}
}

// Every near miss stays unknown in both scopes. The fixtures all type-check, so a
// refusal here comes from the shape and not from a missing type.
func TestSafeDoublingRefusalsStayUnknown(t *testing.T) {
	report, _ := analyzeSource(t, doublingFile)
	if report.IllTyped {
		t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
	}
	for _, anchor := range []string{
		"func StrictGuard", "func ReversedGuard", "func ForeignGuard", "func NamedDivisor",
		"func OtherDivisor", "func NestedDivisor", "func WholeGuard", "func PlusOneGuard",
		"func GuardedParameter", "func ParenGuard", "func ShadowedGuard", "func StrictAndAdd",
		"func AddUpdate", "func ThreeUpdate", "func ShiftTwo", "func NamedFactor",
		"func SpelledAdd", "func SpelledSource", "func SpelledShiftSource", "func OtherTarget",
		"func ExtraLoopWork", "func MutatedParameter", "func ExtraBodyStatement",
		"func ExtraSetupStatement", "func SeededTwo", "func SeededName", "func SeededPair",
		"func SeededGlobal", "func WrongReturn", "func LoopHeader", "func OwnsSize",
		"func TwoParams", "func WidthMismatch", "func NamedResult", "func (r Rank) Receiver",
	} {
		declaration := findResult(t, report, doublingFile, analysis.TargetFunction, anchor)
		if declaration == nil {
			t.Fatalf("no function result for %q", anchor)
		}
		if got := describeBound(*declaration); got != boundUnknown {
			t.Errorf("%s: declaration reports %s, want it to stay unknown\n  reason: %s",
				anchor, got, declaration.Reason)
		}
		if declaration.Space != nil {
			t.Errorf("%s: the refused declaration carries a storage record %+v", anchor, *declaration.Space)
		}
	}
	for _, anchor := range []string{
		"for p < n/2 { p *= 2 }", "for n/2 <= p { p *= 2 }", "for p <= other/2 { p *= 2 }",
		"for p <= n/two { p *= 2 }", "for p <= n/3 { p *= 2 }", "for p <= n/2/2 { p *= 2 }",
		"for p <= n { p *= 2 }", "for p <= n/2+1 { p *= 2 }", "for n <= p { p *= 2 }",
		"for (p) <= n/2 { p *= 2 }", "for p <= limit/2 { p *= 2 }", "for p <= n/2+1 { p <<= 1 }",
		"for p <= n/2 { p += 2 }", "for p <= n/2 { p *= 3 }", "for p <= n/2 { p <<= 2 }",
		"for p <= n/2 { p = p * two }", "for p <= n/2 { p = p + 2 }", "for p <= n/2 { p = n * 2 }",
		"for p <= n/2 { p = other << 1 }", "for p <= n/2 { other *= 2 }",
		"for p <= n/2 { p *= 2; p++ }", "for p <= n/2 { n = p; p *= 2 }",
		"for p <= n/2 { p *= 2 }; p++; return", "for i := 0; p <= n/2; i++ { p *= 2 }",
	} {
		loop := findResult(t, report, doublingFile, analysis.TargetStatement, anchor)
		if loop == nil {
			t.Fatalf("no statement result for %q", anchor)
		}
		if got := describeBound(*loop); got != boundUnknown {
			t.Errorf("%s: loop reports %s, want it to stay unknown", anchor, got)
		}
		if loop.Space != nil {
			t.Errorf("%s: the refused loop carries a storage record %+v", anchor, *loop.Space)
		}
	}
}

// The proof fails closed on a declaration the checker reported a problem in, even
// though the loop shape is the proved one.
func TestSafeDoublingRefusesTypeGaps(t *testing.T) {
	const src = "package demo\n\nfunc FloorPower(n int) int { p := 1; for p <= n/2 { p *= 2 }; " +
		"return p + missing }\n"
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatal("the fixture is expected to carry a type error")
	}
	for _, target := range []struct {
		kind   analysis.TargetKind
		anchor string
	}{
		{analysis.TargetFunction, "func FloorPower"},
		{analysis.TargetStatement, "for p <= n/2"},
	} {
		result := findResult(t, report, src, target.kind, target.anchor)
		if result == nil {
			t.Fatalf("no %s result for %q", target.kind, target.anchor)
		}
		if got := describeBound(*result); got != boundUnknown {
			t.Errorf("%s: reports %s, want it to stay unknown\n  reason: %s",
				target.anchor, got, result.Reason)
		}
		if result.Space != nil {
			t.Errorf("%s: the proof fails closed, yet a storage record %+v survives",
				target.anchor, *result.Space)
		}
	}
}

// The bound rests on two claims worked out here by hand rather than by the analyzer: the
// guard admits exactly the floor of the base two logarithm of the clamped entry value as
// passes, and every doubling that guard admits stays within the parameter's own range.
//
// Boundary values: negatives and zero admit no pass, one admits none either because the
// halved value is zero, each power of two and its neighbours straddle a doubling, and
// the largest int is the value the no-overflow claim has to survive. On a 64-bit int
// MaxInt is 2^63 - 1, its halved value is 2^62 - 1, so the last admitted doubling
// produces 2^62 and the guard then fails: 62 passes, one guard more.
func TestSafeDoublingBoundaryCounts(t *testing.T) {
	for _, value := range []int{
		math.MinInt, -9, -2, -1, 0, 1, 2, 3, 4, 5, 7, 8, 9, 15, 16, 17, 31, 32, 63, 64, math.MaxInt,
	} {
		product, passes, guards := 1, 0, 1
		for product <= value/2 {
			// The guard admits a positive product of at most half the value, so the
			// doubling below cannot leave the value's own range.
			if product < 1 || product > math.MaxInt/2 {
				t.Fatalf("n = %d: the guard admits the overflow-prone product %d", value, product)
			}
			product *= 2
			passes++
			guards++
			if product > value {
				t.Fatalf("n = %d: the product %d passed the value", value, product)
			}
		}
		size := max(value, 1)
		if passes != bits.Len(uint(size))-1 {
			t.Errorf("n = %d: %d passes, want %d", value, passes, bits.Len(uint(size))-1)
		}
		if guards != passes+1 {
			t.Errorf("n = %d: %d guard evaluations, want %d", value, guards, passes+1)
		}
		if ended := 1 << uint(passes); product != ended {
			t.Errorf("n = %d: the product ended at %d, want %d", value, product, ended)
		}
	}
}

// TestPackageDoublingSiblingIsolation covers the package context of the doubling proof.
// In isolation the proved shape earns its logarithmic bound and the declaration-only
// storage record, and an unrelated broken sibling never erases that valid result because
// every file carries its own diagnostics.
//
// A sibling declaring type int = int32 is a different matter: package scope shadows the
// predeclared name, so the signature no longer denotes builtin int, while the untyped
// constant in `p := 1` still defaults to builtin int. The guard and the return then
// mismatch int against int32 inside the function file, which carries the type gap, and
// the proof refuses both scopes: unknown time at the declaration and the loop, no storage.
func TestPackageDoublingSiblingIsolation(t *testing.T) {
	const fn = "func FloorPower(n int) int { p := 1; for p <= n/2 { p *= 2 }; return p }"
	fnSrc := "package p\n" + fn + "\n"
	const decl, loop = "func FloorPower", "for p <= n/2 { p *= 2 }"

	established := func(t *testing.T, report analysis.Report) {
		t.Helper()
		declaration := findResult(t, report, fnSrc, analysis.TargetFunction, decl)
		statement := findResult(t, report, fnSrc, analysis.TargetStatement, loop)
		if declaration == nil || statement == nil {
			t.Fatalf("no declaration or loop result")
		}
		for label, result := range map[string]*analysis.Result{"declaration": declaration, "loop": statement} {
			if got := describeBound(*result); got != "Θ(1 + log₂ N)/established" {
				t.Errorf("%s: bound = %s, want the established logarithmic bound\n  reason: %s",
					label, got, result.Reason)
			}
			if result.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s: growth = %v, want the logarithmic class", label, result.Time.Growth)
			}
		}
		requireLoopReuseSpace(t, decl, declaration.Space, "reuses that same fixed-width int local in place")
		if statement.Space != nil {
			t.Errorf("loop: carries a storage record %+v the proof attaches to the declaration alone",
				*statement.Space)
		}
	}

	t.Run("established in isolation", func(t *testing.T) {
		files, set := syntax.DiscoverTogether([]source.Snapshot{packageInput("floor.go", fn)})
		report := packageReports(t, files, set)[0]
		if report.IllTyped {
			t.Fatalf("the fixture does not type-check: %v", report.TypeErrors)
		}
		established(t, report)
	})

	t.Run("broken sibling preserves the bound", func(t *testing.T) {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("floor.go", fn), packageInput("broken.go", "var unseen = missing"),
		})
		reports := packageReports(t, files, set)
		if !reports[1].IllTyped {
			t.Errorf("the sibling is expected to carry its own problem: %v", reports[1].TypeErrors)
		}
		if reports[0].IllTyped {
			t.Fatalf("an unrelated sibling marked the proved file ill typed: %v", reports[0].TypeErrors)
		}
		established(t, reports[0])
	})

	t.Run("int alias sibling refuses the bound", func(t *testing.T) {
		files, set := syntax.DiscoverTogether([]source.Snapshot{
			packageInput("floor.go", fn), packageInput("alias.go", "type int = int32"),
		})
		report := packageReports(t, files, set)[0]
		if !report.IllTyped || len(report.TypeErrors) == 0 {
			t.Fatalf("the signature no longer denotes builtin int, so the file carries the type gap: %v",
				report.TypeErrors)
		}
		for _, target := range []struct {
			kind   analysis.TargetKind
			anchor string
		}{
			{analysis.TargetFunction, decl}, {analysis.TargetStatement, loop},
		} {
			result := findResult(t, report, fnSrc, target.kind, target.anchor)
			if result == nil {
				t.Fatalf("no %s result for %q", target.kind, target.anchor)
			}
			if got := describeBound(*result); got != boundUnknown {
				t.Errorf("%s: reports %s, want it to stay unknown\n  reason: %s",
					target.anchor, got, result.Reason)
			}
			if result.Time.Growth == analysis.GrowthLogarithmic {
				t.Errorf("%s: claims a logarithmic class the type gap never proves", target.anchor)
			}
			if result.Space != nil {
				t.Errorf("%s: the proof refuses, yet a storage record %+v survives",
					target.anchor, *result.Space)
			}
		}
	})
}
