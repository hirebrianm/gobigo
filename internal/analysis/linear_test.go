package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestLinearDeclarationIsLifted covers the positive half of the composition: the
// narrow shapes a declaration body may have for its one proved loop to lift the
// declaration's own bound.
//
// Reasoning: each fixture holds one or two range loops the rules proved linear, and
// every other direct statement is a straight-line fixed-width scalar operation the
// rules also bound. The lift is per invocation, so the declaration states the same
// bound and the same size the loop does, and the loop's own count is untouched. The
// first fixture is the canonical Sum: a declaration, the loop, and a return. The
// others vary one thing at a time — no return at all, a second straight-line
// statement before the loop, an increment after it, a body with a nested declaration
// — and each still lifts, because none of them can skip the loop, end the invocation
// early, or change the length it counted. The last fixture ranges one parameter twice
// in sequence: the two proved loops then lift the same single size, which is what the
// sequential composition states for that shape.
func TestLinearDeclarationIsLifted(t *testing.T) {
	cases := map[string]string{
		"the canonical sum": `package demo

func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"no return at all": `package demo

func Touch(values []int) {
	total := 0
	for _, v := range values {
		total += v
	}
}
`,
		"two statements before the loop": `package demo

func Twice(values []int) int {
	first := 0
	second := 0
	for _, v := range values {
		first += v
		second += v
	}
	return first + second
}
`,
		"a bare var accumulator": `package demo

func Summed(values []int) int {
	var total int
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"a statement after the loop": `package demo

func Bump(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	total++
	return total
}
`,
		"a declaration inside the body": `package demo

func Scaled(values []int) int {
	total := 0
	for _, v := range values {
		doubled := v + v
		total += doubled
	}
	return total
}
`,
		"a return of scalar arithmetic": `package demo

func Scaled(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total*2 + 1
}
`,
		"a scalar parameter beside the slice": `package demo

func Offset(values []int, delta int) int {
	total := 0
	for _, v := range values {
		total += v + delta
	}
	return total
}
`,
		"an empty body": `package demo

func Touch(values []int) {
	for range values {
	}
}
`,
		"two traversals of one slice": `package demo

func Two(values []int) int {
	first := 0
	second := 0
	for _, v := range values {
		first += v
	}
	for _, v := range values {
		second += v
	}
	return first + second
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			result := onlyFunction(t, report)
			if result.Time.Growth != analysis.GrowthLinear {
				t.Fatalf("%s reports growth %d (%s), want the linear class", name,
					result.Time.Growth, describeBound(*result))
			}
			if result.Time.Expression != "1 + n" {
				t.Errorf("%s: expression = %q, want %q", name, result.Time.Expression, "1 + n")
			}
			if got := result.Time.Dimension.Definition; got != "n = len(values)" {
				t.Errorf("%s: dimension = %+v", name, result.Time.Dimension)
			}
			if result.Time.Certainty != analysis.CertaintyEstablished ||
				len(result.Time.Assumptions) != 0 || len(result.Time.Evidence) == 0 {
				t.Errorf("%s: bound is not established with real evidence and no assumption: %+v",
					name, result.Time)
			}
			if result.Trips != nil {
				t.Errorf("%s: the declaration carries a count, which belongs to the loop", name)
			}
		})
	}
}

// A proved loop alone cannot establish the declaration's cost. Refuse
// incomplete traversals, potentially panicking work and unsupported
// combinations. The separate sequential rule covers two traversals, over
// two distinct inputs or over one input twice.
func TestLinearDeclarationRefusals(t *testing.T) {
	cases := map[string]string{
		"a conditional before the loop": `package demo

func Guarded(values []int) int {
	total := 0
	if len(values) > 0 {
		total = 1
	}
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"a return before the loop": `package demo

func First(values []int) int {
	for _, v := range values {
		return v
	}
	return 0
}
`,
		"an index before the loop": `package demo

func Peeking(values []int) int {
	total := values[0]
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"a var with an explicit initializer before the loop": `package demo

func Summed(values []int) int {
	var total int = 0
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"a grouped var before the loop": `package demo

func Summed(values []int) int {
	var (total int)
	for _, v := range values {
		total += v
	}
	return total
}
`,
		// The quotient by the literal 2 in this shape proves (see
		// TestConstantOperandUpdates), so the refusal slot holds the one-premise
		// hazard instead: a runtime divisor the value itself states, which no
		// constant reading can vouch for.
		"a division by the value itself": `package demo

func Halved(values []int) int {
	total := 0
	for _, v := range values {
		total += v / v
	}
	return total
}
`,
		"a variable shift in the body": `package demo

func Shifted(values []int, delta uint) int {
	total := 0
	for _, v := range values {
		total += v << delta
	}
	return total
}
`,
		"a break in the body": `package demo

func Stopped(values []int) int {
	total := 0
	for _, v := range values {
		if v == 0 {
			break
		}
		total += v
	}
	return total
}
`,
		"the ranged slice reassigned before the loop": `package demo

func Resliced(values []int) int {
	values = values[1:]
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"the ranged slice aliased before the loop": `package demo

func Aliased(values []int) int {
	alias := values
	total := 0
	for _, v := range values {
		total += v
	}
	_ = alias
	return total
}
`,
		"a return that indexes the ranged slice": `package demo

func Peeking(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return values[0]
}
`,
		"a return that reads the ranged slice": `package demo

func Sized(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return len(values) + total
}
`,
		"a division in the return": `package demo

func Halved(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return 1 / total
}
`,
		"a remainder in the return": `package demo

func Reduced(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return 1 % total
}
`,
		"a variable shift in the return": `package demo

func Shifted(values []int, delta uint) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return 2 << total
}
`,
		"a second return at the end": `package demo

func Doubled(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	if total < 0 {
		return -total
	}
	return total
}
`,
		"a loop inside a function literal": `package demo

func Wrapped(values []int) int {
	total := 0
	run := func() {
		for _, v := range values {
			total += v
		}
	}
	run()
	return total
}
`,
		"a generic declaration": `package demo

func Generic[T any](values []T) int {
	total := 0
	for _, v := range values {
		total++
	}
	return total
}
`,
		"a method with a generic receiver": `package demo

type Box[T any] struct{ items []T }

func (b *Box[T]) Total() int {
	total := 0
	for _, v := range b.items {
		total++
	}
	return total
}
`,
		"a declaration the checker reported a problem in": `package demo

func Broken(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	var bad int = "text"
	_ = bad
	return total
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			result := onlyFunction(t, report)
			if result.Supported() {
				t.Errorf("%s reports a supported bound: %s (%s)", name, describeBound(*result),
					result.Reason)
			}
			if len(result.Time.Assumptions) != 0 {
				t.Errorf("%s: an unknown bound lists assumptions: %v", name, result.Time.Assumptions)
			}
		})
	}
}

// TestARefusedReturnLeavesTheLoopsOwnBound covers what a refused closing return does
// and does not take away.
//
// Reasoning: the lift is a composition over the declaration, and refusing it refuses
// only the composition. The loop's own bound is proved from the loop's own body, which
// the closing return is not part of, so the traversal still states its exact count and
// its inclusive Θ(1 + n) per entry, and it is the declaration that stays unknown. A
// result read back off the loop is not a bound on the invocation, which is why the
// declaration may refuse while the loop still reports.
func TestARefusedReturnLeavesTheLoopsOwnBound(t *testing.T) {
	const src = `package demo

func Halved(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return 1 / total
}
`
	report, _ := analyzeSource(t, src)
	declaration := findResult(t, report, src, analysis.TargetFunction, "func Halved")
	if declaration == nil {
		t.Fatal("no result for Halved")
	}
	if declaration.Supported() {
		t.Errorf("the declaration lifted a bound past a panicking return: %s", describeBound(*declaration))
	}
	loop := findLoop(t, report, src, "for _, v := range values {")
	if loop.Time.Growth != analysis.GrowthLinear {
		t.Errorf("the loop reports growth %d, want the linear class it proved for itself", loop.Time.Growth)
	}
	if loop.Trips == nil {
		t.Error("the loop lost the exact body count it established")
	}
}

// TestGrowingBoundIsNeverCollapsedIntoAConstant is the regression guard against a
// supported child that grows being summed into a constant.
//
// Reasoning: a body's bound is the sum of its statements' per-execution bounds, and a
// bound that grows with an input size is not one of them. One fixture below holds a
// proved loop beside something the composition refuses, so the ordinary composition
// sees a supported, growing statement next to an unsupported one — and would otherwise
// be tempted to report the whole body as constant. It may not: it stays unknown,
// carries no growth class at all, and names the growing part behind it.
//
// The second fixture is the closure form of the same shape. Its loop sits inside a
// function literal, so the composition never sees a growing statement — it refuses the
// call outright — and the reason therefore names the call rather than a growth. It is
// here because a closure is the other context composeBody serves, and a growing bound
// must not become a constant there either however the body is refused.
func TestGrowingBoundIsNeverCollapsedIntoAConstant(t *testing.T) {
	cases := map[string]struct {
		src string
		// name is the declared name the result is looked up by.
		name string
		// anchor is the source text the declaration begins with.
		anchor string
		// namesTheGrowth states that the reason must name the growing part, which
		// only holds where a proved loop actually reached the composition.
		namesTheGrowth bool
	}{
		"a loop inside a function literal": {
			src: `package demo

func Wrapped(values []int) int {
	total := 0
	run := func() int {
		count := 0
		for _, v := range values {
			count += v
		}
		return count
	}
	total = run()
	return total
}
`,
			name:   "Wrapped",
			anchor: "func Wrapped",
		},
		"a proved loop beside a call": {
			src: `package demo

func Mixed(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	total += helper(total)
	return total
}

func helper(x int) int { return x }
`,
			name:           "Mixed",
			anchor:         "func Mixed",
			namesTheGrowth: true,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			result := findResult(t, report, testCase.src, analysis.TargetFunction, testCase.anchor)
			if result == nil {
				t.Fatalf("no result for %s", testCase.name)
			}
			if result.Supported() {
				t.Errorf("%s reports a supported bound: %s (%s)", testCase.name,
					describeBound(*result), result.Reason)
			}
			if result.Time.Growth == analysis.GrowthConstant {
				t.Errorf("%s reports the constant growth class, which is not a class an unknown bound carries",
					testCase.name)
			}
			if testCase.namesTheGrowth &&
				!strings.Contains(result.Reason, "grows with an input size") &&
				!strings.Contains(result.Reason, "grows with the length of the slice") {
				t.Errorf("%s: reason %q names neither the growing part nor the loop behind it",
					testCase.name, result.Reason)
			}
		})
	}
}

// TestLinearProofIsTypedNotRendered covers the typed representation a consumer reads.
//
// Reasoning: a bound's Expression is a display string and is not evidence of what it
// grows in, so the growth class and the size are carried as typed values beside it.
// The zero Bound therefore asserts no class and no size, a constant bound carries the
// constant class and no size, and a growing bound carries the linear class and the
// very size its count carries — the same record, not a second rendering of it.
func TestLinearProofIsTypedNotRendered(t *testing.T) {
	zero := analysis.Bound{}
	if zero.Kind != analysis.Unknown || zero.Growth != analysis.GrowthNone || zero.Expression != "" {
		t.Errorf("the zero bound asserts %+v, want nothing", zero)
	}
	if zero.Supported() {
		t.Error("the zero bound reports itself supported")
	}

	const src = `package demo

func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}

func Constant(a int, b int) int {
	return a + b
}
`
	report, _ := analyzeSource(t, src)
	growing := findResult(t, report, src, analysis.TargetFunction, "func Sum")
	if growing == nil {
		t.Fatal("no result for Sum")
	}
	if growing.Time.Growth != analysis.GrowthLinear {
		t.Errorf("Sum reports growth %d, want the linear class", growing.Time.Growth)
	}
	if growing.Time.Dimension.Symbol != "n" || growing.Time.Dimension.Name != "values" {
		t.Errorf("Sum's dimension = %+v", growing.Time.Dimension)
	}
	constant := findResult(t, report, src, analysis.TargetFunction, "func Constant")
	if constant == nil {
		t.Fatal("no result for Constant")
	}
	if constant.Time.Growth != analysis.GrowthConstant {
		t.Errorf("Constant reports growth %d, want the constant class", constant.Time.Growth)
	}
	if constant.Time.Dimension != (analysis.Dimension{}) {
		t.Errorf("a constant bound carries a size: %+v", constant.Time.Dimension)
	}
}

// TestLinearSymbolFollowsTheParameter covers the size symbol when the source already
// uses n for the ranged parameter itself.
//
// Reasoning: n is the symbol a bound is written in, and it yields when the parameter
// owns that name, so `func Sum(n []int)` is stated in m and the definition is
// m = len(n). Both the loop's bound and the declaration's lifted bound use the one
// symbol, and neither renders an n that also names the slice.
func TestLinearSymbolFollowsTheParameter(t *testing.T) {
	const src = `package demo

func Sum(n []int) int {
	total := 0
	for _, v := range n {
		total += v
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	declaration := findResult(t, report, src, analysis.TargetFunction, "func Sum")
	if declaration == nil {
		t.Fatal("no result for Sum")
	}
	if declaration.Time.Expression != "1 + m" {
		t.Errorf("declaration expression = %q, want %q", declaration.Time.Expression, "1 + m")
	}
	loop := findLoop(t, report, src, "for _, v := range n {")
	if loop.Time.Expression != "1 + m" {
		t.Errorf("loop expression = %q, want %q", loop.Time.Expression, "1 + m")
	}
	for _, result := range []analysis.Result{*declaration, loop} {
		if got := result.Time.Dimension.Definition; got != "m = len(n)" {
			t.Errorf("definition = %q, want %q", got, "m = len(n)")
		}
		if strings.Contains(result.Reason, "n = len(n)") {
			t.Errorf("the reason defines n by itself: %q", result.Reason)
		}
	}
}

// onlyFunction returns the one function declaration result of a report.
func onlyFunction(t *testing.T, report analysis.Report) *analysis.Result {
	t.Helper()
	var found *analysis.Result
	for index := range report.Results {
		result := &report.Results[index]
		if result.Kind != analysis.TargetFunction {
			continue
		}
		if found != nil {
			t.Fatalf("the report holds more than one declaration result")
		}
		found = result
	}
	if found == nil {
		t.Fatalf("no declaration result in:\n%s", dumpResults(report))
	}
	return found
}

func TestRangeScalarConversion(t *testing.T) {
	input := packageInput("fold.go", `const scale = 1099511628211
func Fold(h uint64, line []byte) uint64 {
	for _, c := range line {
		h = (h ^ uint64(c)) * scale
	}
	return h
}`)
	src := string(input.Data)
	loaded := directoryLoad(t, input)
	report := directoryReport(t, loaded, "fold.go")
	loop := resultAt(t, report, src, "for _, c")
	for _, result := range []analysis.Result{declarationOf(t, report, "Fold"), loop} {
		b := result.Time
		if b.Growth != analysis.GrowthLinear || b.Expression != "1 + n" || b.Dimension.Definition != "n = len(line)" ||
			b.Certainty != analysis.CertaintyEstablished || len(b.Assumptions) != 0 || len(b.Evidence) == 0 {
			t.Errorf("want established linear traversal, got %+v", b)
		}
	}
	if loop.Trips == nil || loop.Trips.Dimension != loop.Time.Dimension || loop.Trips.Certainty != analysis.CertaintyEstablished {
		t.Errorf("want exactly len(line) body entries, got %+v", loop.Trips)
	}
	update := resultAt(t, report, src, "h = (h")
	if update.Time.Growth != analysis.GrowthConstant || update.Time.Certainty != analysis.CertaintyEstablished ||
		update.Cumulative == nil || update.Cumulative.Count != "n" || update.Cumulative.Expression != "n" ||
		update.Cumulative.Dimension != loop.Time.Dimension || update.Cumulative.Kind != analysis.Theta {
		t.Errorf("want constant per update and linear cumulative work, got %+v", update)
	}

	// Even the same files presented as an arbitrary selection cannot settle uint64.
	isolated, _ := analyzeSource(t, src)
	for _, partial := range []analysis.Report{isolated, packageReports(t, loaded.Files, loaded.FileSet)[0]} {
		unproved := resultAt(t, partial, src, "for _, c")
		if unproved.Time.Supported() || unproved.Trips != nil || declarationOf(t, partial, "Fold").Time.Supported() ||
			resultAt(t, partial, src, "h = (h").Cumulative != nil {
			t.Error("unchecked siblings could turn the conversion into a call")
		}
	}
}

func TestRangeConversionDimensions(t *testing.T) {
	const src = `package p
type Word = uint8
func Sum(n, other []uint64, total Word) Word {
	for i := range n { total += Word(n[i]) }
	for _, v := range other { total += Word(v) }
	return total
}`
	report, _ := analyzeSource(t, src)
	sum := declarationOf(t, report, "Sum")
	if sum.Time.Growth != analysis.GrowthSequentialRanges || sum.Time.Dimension.Name != "n" ||
		sum.Time.InnerDimension.Name != "other" || sum.Time.Dimension.Symbol == sum.Time.InnerDimension.Symbol ||
		sum.Time.Certainty != analysis.CertaintyEstablished {
		t.Fatalf("expected two independent lengths, got %+v", sum.Time)
	}
}

func TestRangeConversionRefusals(t *testing.T) {
	for _, tc := range []struct{ name, sibling, body string }{
		{"shadowing leaf", "func uint32(c byte) int { return 1 }", "h += uint32(c)"},
		{"unrelated binding", "func Other(uint32 int) {}", "h += int(uint32(c))"},
		{"duplicate import", "import x \"a\"\nimport x \"b\"", "h += int(uint32(c))"},
		{"broken alias", "type Word = int\ntype Word = byte", "h += Word(c)"},
		{"early exit", "", "h += int(uint32(c)); break"},
		{"range value mutation", "", "c++; h += int(uint32(c))"},
		{"slice mutation", "", "xs = xs[:0]; h += int(uint32(c))"},
		{"division", "", "h += int(1 / c)"},
		{"offset", "", "h += int(xs[i+1]) + int(c)"},
		{"other length", "", "h += int(ys[i]) + int(c)"},
		{"callback", "", "h += int(f(c))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := packageInput("fold.go", `func Fold(xs, ys []byte, f func(byte) byte) int {
	h := 0
	for i, c := range xs {
		h += i
		`+tc.body+`
	}
	return h
}`)
			report := directoryReport(t, directoryLoad(t, input, packageInput("other.go", tc.sibling)), "fold.go")
			if report.IllTyped {
				t.Fatal(report.TypeErrors)
			}
			loop := resultAt(t, report, string(input.Data), "for i, c")
			if loop.Time.Supported() || loop.Trips != nil || declarationOf(t, report, "Fold").Time.Supported() {
				t.Errorf("unexpected traversal proof: %+v", loop)
			}
		})
	}
}
