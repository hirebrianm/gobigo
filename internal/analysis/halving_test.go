package analysis_test

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestHalvingLoopCountsAreExact covers the positive half of the halving rule: both
// canonical spellings, ordinary signed and unsigned widths, a named integer type, a
// value and a pointer receiver, and the symbol that yields when the parameter itself
// is named N.
//
// Reasoning: the loop tests its own integer parameter above one and halves that same
// parameter in its one body statement, so the number of body entries and the number
// of guard evaluations are both determined by the value the parameter held when the
// loop was entered. Integer division on a value above one strictly decreases it and
// reaches one, so the body runs ⌊log₂ N⌋ times where N is the maximum of one and
// that value, and the guard is evaluated once more than the body ran — once before
// each entry and once when it fails.
//
// What is asserted is as much about the loop's own result as about the counts: the
// inclusive time is now proved logarithmic in the same size the counts are stated in,
// with established evidence and no assumption, no range fact is invented for it, and
// the reason says which construct the loop is.
func TestHalvingLoopCountsAreExact(t *testing.T) {
	cases := map[string]struct {
		src    string
		loop   string
		name   string
		symbol string
	}{
		"the division spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n = n / 2
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"the divide-assign spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"the shift spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n = n >> 1
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"the shift-assign spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 1
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"an unsigned width": {
			src: `package demo

func Halve(n uint64) uint64 {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"a narrow signed width": {
			src: `package demo

func Halve(n int8) int8 {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"a named integer type": {
			src: `package demo

type count int

func Halve(n count) count {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"a pointer receiver": {
			src: `package demo

type box struct{ limit int }

func (b *box) Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"a parameter that already owns the symbol": {
			src: `package demo

func Halve(N int) int {
	for N > 1 {
		N /= 2
	}
	return N
}
`,
			loop: "for N > 1 {", name: "N", symbol: "M",
		},
		"the guard written the other way round": {
			src: `package demo

func Halve(n int) int {
	for 1 < n {
		n /= 2
	}
	return n
}
`,
			loop: "for 1 < n {", name: "n", symbol: "N",
		},
		"the inclusive guard": {
			src: `package demo

func Halve(n int) int {
	for n >= 2 {
		n /= 2
	}
	return n
}
`,
			loop: "for n >= 2 {", name: "n", symbol: "N",
		},
		"the inclusive guard written the other way round": {
			src: `package demo

func Halve(n int) int {
	for 2 <= n {
		n >>= 1
	}
	return n
}
`,
			loop: "for 2 <= n {", name: "n", symbol: "N",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			loop := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.loop)
			if loop == nil {
				t.Fatalf("no statement result begins with %q", testCase.loop)
			}
			checkHalving(t, *loop, testCase.name, testCase.symbol)
			if !strings.Contains(loop.Reason, "halving loop") {
				t.Errorf("reason %q does not name the halving loop", loop.Reason)
			}
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s: growth = %d (%s), want the logarithmic class", name, loop.Time.Growth,
					describeBound(*loop))
			}
			if want := "1 + log₂ " + testCase.symbol; loop.Time.Expression != want {
				t.Errorf("%s: expression = %q, want %q", name, loop.Time.Expression, want)
			}
			if loop.Trips != nil || loop.Cumulative != nil {
				t.Errorf("the loop carries a range fact: trips %+v cumulative %+v", loop.Trips, loop.Cumulative)
			}
		})
	}
}

// TestHalvingCountsBelongToTheLoopAlone covers the scope of the fact: the loop
// statement carries the two counts and no other result in the file does.
func TestHalvingCountsBelongToTheLoopAlone(t *testing.T) {
	const src = `package demo

func Halve(n int) int {
	step := 0
	for n > 1 {
		n /= 2
	}
	return step + n
}
`
	report, _ := analyzeSource(t, src)
	loop := findResult(t, report, src, analysis.TargetStatement, "for n > 1 {")
	if loop == nil {
		t.Fatal("no statement result begins with the loop")
	}
	for i := range report.Results {
		if &report.Results[i] == loop {
			continue
		}
		if report.Results[i].Halving != nil {
			t.Errorf("result %d (%s line %d) carries counts: %+v", i, report.Results[i].Kind,
				report.Results[i].Target.Range.Start.Line, *report.Results[i].Halving)
		}
	}
}

// TestHalvingCountsAreRefusedForUnsupportedShapes covers the negatives: every shape
// the rule does not cover states no counts.
//
// Reasoning: the counts follow from two facts about one loop — that it is a direct
// statement of one non-generic declaration's own body, and that its guard and its
// single body statement operate on one and the same fixed-width integer parameter.
// Each fixture below breaks one of those facts, so a count would be a claim about a
// different loop than the one the source holds.
func TestHalvingCountsAreRefusedForUnsupportedShapes(t *testing.T) {
	cases := map[string]string{
		"a header with an init or a post clause": `package demo

func Halve(n int) int {
	for i := 0; n > 1; i++ {
		n /= 2
	}
	return n
}
`,
		"a short declaration instead of a halving": `package demo

func Halve(n int) int {
	for n > 1 {
		n := n / 2
	}
	return n
}
`,
		"a left shift instead of a halving": `package demo

func Halve(n int) int {
	for n > 1 {
		n <<= 1
	}
	return n
}
`,
		"a guard on a different literal": `package demo

func Halve(n int) int {
	for n > 0 {
		n /= 2
	}
	return n
}
`,
		"a guard that is not above": `package demo

func Halve(n int) int {
	for n >= 1 {
		n /= 2
	}
	return n
}
`,
		"a reversed guard on the wrong literal": `package demo

func Halve(n int) int {
	for 2 < n {
		n /= 2
	}
	return n
}
`,
		"a divisor that is not two": `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 3
	}
	return n
}
`,
		"a guard against a name rather than a literal": `package demo

var limit = 1

func Halve(n int) int {
	for n > limit {
		n /= 2
	}
	return n
}
`,
		"a body with a second statement": `package demo

func Halve(n int) int {
	step := 0
	for n > 1 {
		n /= 2
		step++
	}
	return step + n
}
`,
		"a body that ends early": `package demo

func Halve(n int) int {
	for n > 1 {
		if n == 3 {
			break
		}
		n /= 2
	}
	return n
}
`,
		"a local variable rather than a parameter": `package demo

func Halve(limit int) int {
	n := limit
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a field rather than a parameter": `package demo

type box struct{ n int }

func Halve(b box) int {
	for b.n > 1 {
		b.n /= 2
	}
	return b.n
}
`,
		"a local declared from the receiver": `package demo

type box struct{ n int }

func (b box) Halve() int {
	n := b.n
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a package-level variable": `package demo

var n = 16

func Halve() int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a floating-point parameter": `package demo

func Halve(n float64) float64 {
	for n > 1 {
		n = n / 2
	}
	return n
}
`,
		"a non-integer parameter": `package demo

func Halve(n string) string {
	for n > "1" {
		n = n[1:]
	}
	return n
}
`,
		"a shadowed name": `package demo

func Halve(n int) int {
	other := n
	for other > 1 {
		other /= 2
	}
	return n
}
`,
		"a loop inside a function literal": `package demo

func Halve(n int) int {
	run := func() int {
		for n > 1 {
			n /= 2
		}
		return n
	}
	return run()
}
`,
		"a loop inside another loop": `package demo

func Halve(n int, m int) int {
	for m > 0 {
		for n > 1 {
			n /= 2
		}
		m--
	}
	return n
}
`,
		"a labeled loop": `package demo

func Halve(n int) int {
loop:
	for n > 1 {
		n /= 2
	}
	break loop
}
`,
		"a loop inside a conditional": `package demo

func Halve(n int) int {
	if n > 1 {
		for n > 1 {
			n /= 2
		}
	}
	return n
}
`,
		"a generic declaration": `package demo

func Halve[T ~int](n T) T {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a generic pointer receiver": `package demo

type box[T ~int] struct{}

func (b *box[T]) Halve(n T) T {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a declaration the checker reported a problem in": `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n + undefinedName
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for i, result := range report.Results {
				if result.Halving != nil {
					t.Errorf("result %d (%s line %d) carries counts: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Halving)
				}
			}
		})
	}
}

// TestAnOrdinaryLoopKeepsItsOwnReason covers the boundary the refusals leave: a loop
// the rule does not recognize still reports the analysis's ordinary reason for a
// loop.
func TestAnOrdinaryLoopKeepsItsOwnReason(t *testing.T) {
	const src = `package demo

func Walk(n int) int {
	total := 0
	for i := 0; i < n; i++ {
		total += i
	}
	// Returning a different value keeps this outside the integer traversal rule.
	return total + 1
}
`
	report, _ := analyzeSource(t, src)
	loop := findResult(t, report, src, analysis.TargetStatement, "for i := 0; i < n; i++ {")
	if loop == nil {
		t.Fatal("no statement result begins with the loop")
	}
	if !strings.Contains(loop.Reason, "could not prove this loop's total cost") {
		t.Errorf("reason %q does not name the ordinary unknown for a loop", loop.Reason)
	}
	if loop.Halving != nil {
		t.Errorf("an ordinary loop carries counts: %+v", *loop.Halving)
	}
}

// TestHalvingCountsAreDeterministic covers the report's own guarantee: analyzing the
// same file twice states the same counts.
func TestHalvingCountsAreDeterministic(t *testing.T) {
	const src = `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`
	first, _ := analyzeSource(t, src)
	second, _ := analyzeSource(t, src)
	if len(first.Results) != len(second.Results) {
		t.Fatalf("the two reports hold %d and %d results", len(first.Results), len(second.Results))
	}
	for i := range first.Results {
		if first.Results[i].Halving == nil || second.Results[i].Halving == nil {
			continue
		}
		if fmt.Sprint(*first.Results[i].Halving) != fmt.Sprint(*second.Results[i].Halving) {
			t.Errorf("result %d differs between the two reports:\n%+v\n%+v", i,
				*first.Results[i].Halving, *second.Results[i].Halving)
		}
	}
}

// TestTheCountsMatchTheLoopTheyDescribe checks the arithmetic the rule asserts by
// hand, over the values a reader would reason about: the extremes of an integer
// width, the values at or below one, the neighbours of a power of two.
//
// Reasoning: N is the maximum of one and the value at loop entry. Running the
// canonical loop over that value counts its body entries with integer division alone,
// and that count is the number of halvings until the value reaches one, which is
// ⌊log₂ N⌋. The guarded right shift is counted the same way over the original entry
// value: the guard admits only values above one, so on every value it admits the
// shift is the floor of half of it and the two operations count alike, while every
// entry at or below one never enters the body under either. The guard runs once
// before every entry and once more when it fails, so it runs exactly one more time
// than the body did — including at zero and one, where the body never runs and the
// guard still runs once. No floating-point logarithm is involved on either side.
func TestTheCountsMatchTheLoopTheyDescribe(t *testing.T) {
	cases := []struct {
		entry  int64
		body   int
		guards int
	}{
		{entry: math.MinInt64, body: 0, guards: 1},
		{entry: -8, body: 0, guards: 1},
		{entry: -1, body: 0, guards: 1},
		{entry: 0, body: 0, guards: 1},
		{entry: 1, body: 0, guards: 1},
		{entry: 2, body: 1, guards: 2},
		{entry: 3, body: 1, guards: 2},
		{entry: 4, body: 2, guards: 3},
		{entry: 5, body: 2, guards: 3},
		{entry: 7, body: 2, guards: 3},
		{entry: 8, body: 3, guards: 4},
		{entry: 9, body: 3, guards: 4},
		{entry: 1023, body: 9, guards: 10},
		{entry: 1024, body: 10, guards: 11},
		{entry: 1 << 62, body: 62, guards: 63},
		{entry: math.MaxInt64, body: 62, guards: 63},
	}
	for _, testCase := range cases {
		remaining := testCase.entry
		if remaining < 1 {
			remaining = 1
		}
		body := 0
		for remaining > 1 {
			remaining /= 2
			body++
		}
		if body != testCase.body {
			t.Errorf("entry %d runs its body %d times, want %d", testCase.entry, body, testCase.body)
		}
		if guards := body + 1; guards != testCase.guards {
			t.Errorf("entry %d evaluates its guard %d times, want %d", testCase.entry, guards, testCase.guards)
		}
		shifted := testCase.entry
		shiftBody := 0
		for shifted > 1 {
			shifted >>= 1
			shiftBody++
		}
		if shiftBody != testCase.body {
			t.Errorf("entry %d shifts %d times, want %d", testCase.entry, shiftBody, testCase.body)
		}
		if guards := shiftBody + 1; guards != testCase.guards {
			t.Errorf("entry %d evaluates its guard %d times while shifting, want %d", testCase.entry, guards,
				testCase.guards)
		}
	}
}

// TestHalvingDeclarationIsLifted covers the narrow declaration lift: the shapes a
// body may have for its one proved halving loop to lift the declaration's own bound.
//
// Reasoning: the loop is the body's first statement, so nothing before it can have
// changed the parameter, and the value at function entry is the value the loop counts.
// The size the loop is stated in is therefore also the invocation's dimension, and the
// declaration states the same bound, the same dimension, and the same symbol as the
// loop does. Each fixture holds exactly one proved halving loop and at most a closing
// return over that same parameter or a literal; the loop's own counts are untouched.
func TestHalvingDeclarationIsLifted(t *testing.T) {
	cases := map[string]struct {
		src    string
		name   string
		symbol string
	}{
		"the loop alone": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"the division spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n = n / 2
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"the shift spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n = n >> 1
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"the shift-assign spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 1
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"no return at all": {
			src: `package demo

func Halve(n int) {
	for n > 1 {
		n /= 2
	}
}
`,
			name: "n", symbol: "N",
		},
		"a return of an integer literal": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return 1
}
`,
			name: "n", symbol: "N",
		},
		"an unsigned width": {
			src: `package demo

func Halve(n uint32) uint32 {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"a named integer type": {
			src: `package demo

type count int

func Halve(n count) count {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"a pointer receiver": {
			src: `package demo

type box struct{ limit int }

func (b *box) Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"a parameter that already owns the symbol": {
			src: `package demo

func Halve(N int) int {
	for N > 1 {
		N /= 2
	}
	return N
}
`,
			name: "N", symbol: "M",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("%s reports growth %d (%s), want the logarithmic class", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
			if want := "1 + log₂ " + testCase.symbol; declaration.Time.Expression != want {
				t.Errorf("%s: expression = %q, want %q", name, declaration.Time.Expression, want)
			}
			if want := testCase.symbol + " = max(1, " + testCase.name + ")"; declaration.Time.Dimension.Definition !=
				want {
				t.Errorf("%s: dimension = %+v, want the definition %q", name, declaration.Time.Dimension, want)
			}
			if declaration.Time.Dimension.Name != testCase.name {
				t.Errorf("%s: dimension names %q, want %q", name, declaration.Time.Dimension.Name, testCase.name)
			}
			if declaration.Time.Certainty != analysis.CertaintyEstablished ||
				len(declaration.Time.Assumptions) != 0 || len(declaration.Time.Evidence) == 0 {
				t.Errorf("%s: bound is not established with real evidence and no assumption: %+v", name,
					declaration.Time)
			}
			if declaration.Trips != nil || declaration.Cumulative != nil || declaration.Halving != nil {
				t.Errorf("%s: the declaration carries a per-statement fact: %+v", name, declaration)
			}
			// The loop keeps its own counts and its own bound: the lift adds a claim
			// about the invocation and moves nothing off the statement it came from.
			loop := findResult(t, report, testCase.src, analysis.TargetStatement,
				"for "+testCase.name+" > 1 {")
			if loop == nil {
				t.Fatal("no statement result begins with the loop")
			}
			checkHalving(t, *loop, testCase.name, testCase.symbol)
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s: the loop reports growth %d (%s)", name, loop.Time.Growth, describeBound(*loop))
			}
		})
	}
}

// TestHalvingDeclarationRefusals covers everything that keeps a declaration unknown
// even where the loop itself has a proved logarithmic bound.
//
// Reasoning: the lift rests on one fact — nothing between the invocation and the loop
// can change the parameter the size is the value of, and nothing else in the body
// performs work the loop's bound does not cover. Each fixture breaks exactly one of
// those, so a declaration bound would be a claim about a different quantity than the
// loop counted. A body with two loops is the growing-child case: it stays unknown
// rather than collapsing either bound into a constant.
func TestHalvingDeclarationRefusals(t *testing.T) {
	cases := map[string]string{
		"a reassignment before the loop": `package demo

func Halve(n int) int {
	n = 4
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a local before the loop": `package demo

func Halve(limit int) int {
	n := limit
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a return before the loop": `package demo

func Halve(n int) int {
	if n < 1 {
		return 0
	}
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a second loop after the proved one": `package demo

func Halve(n int, m int) int {
	for n > 1 {
		n /= 2
	}
	for m > 1 {
		m /= 2
	}
	return n + m
}
`,
		"a linear loop after the proved one": `package demo

func Halve(n int, values []int) int {
	for n > 1 {
		n /= 2
	}
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`,
		"a statement after the loop that is not a return": `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	step := 1
	return step
}
`,
		"a closing return over an index": `package demo

func Halve(n int, values []int) int {
	for n > 1 {
		n /= 2
	}
	return values[n]
}
`,
		"a closing return over a division": `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n / 2
}
`,
		"a closing return over another parameter": `package demo

func Halve(n int, m int) int {
	for n > 1 {
		n /= 2
	}
	return m
}
`,
		"a closing return over a call": `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return abs(n)
}
`,
		"a loop inside a function literal": `package demo

func Halve(n int) int {
	run := func() int {
		for n > 1 {
			n /= 2
		}
		return n
	}
	return run()
}
`,
		"a generic declaration": `package demo

func Halve[T ~int](n T) T {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		"a loop the rules refuse": `package demo

func Halve(n int) int {
	step := 0
	for n > 1 {
		n /= 2
		step++
	}
	return step + n
}
`,
		"a declaration the checker reported a problem in": `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n + undefinedName
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth == analysis.GrowthLogarithmic {
				t.Errorf("%s lifts a logarithmic bound: %s", name, describeBound(*declaration))
			}
			if declaration.Time.Growth == analysis.GrowthConstant {
				t.Errorf("%s reports a constant bound for a body holding a growing loop: %s", name,
					describeBound(*declaration))
			}
			// A shape the lift refuses states no storage record either.
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("%s: the %s result %q states a storage record %+v this shape does not prove",
						name, result.Kind, result.Name, *result.Space)
				}
			}
		})
	}
}

// checkHalving asserts one loop's counts against the size they are stated in.
func checkHalving(t *testing.T, loop analysis.Result, name, symbol string) {
	t.Helper()
	halving := loop.Halving
	if halving == nil {
		t.Fatal("the loop carries no counts")
	}
	if halving.Scope != "per entry into this loop" {
		t.Errorf("scope = %q", halving.Scope)
	}
	if halving.Certainty != analysis.CertaintyEstablished {
		t.Errorf("certainty = %v, want established", halving.Certainty)
	}
	if halving.Dimension.Name != name {
		t.Errorf("dimension name = %q, want %q", halving.Dimension.Name, name)
	}
	if halving.Dimension.Symbol != symbol {
		t.Errorf("dimension symbol = %q, want %q", halving.Dimension.Symbol, symbol)
	}
	if want := symbol + " = max(1, " + name + ")"; halving.Dimension.Definition != want {
		t.Errorf("dimension definition = %q, want %q", halving.Dimension.Definition, want)
	}
	if halving.Body != "⌊log₂ "+symbol+"⌋" {
		t.Errorf("body count = %q", halving.Body)
	}
	if halving.Guards != "⌊log₂ "+symbol+"⌋ + 1" {
		t.Errorf("guard count = %q", halving.Guards)
	}
	if halving.Guards == halving.Body {
		t.Error("the guard count does not differ from the body count")
	}
	if len(halving.Evidence) == 0 {
		t.Fatal("the counts carry no evidence")
	}
	for _, clause := range halving.Evidence {
		if strings.TrimSpace(clause) == "" {
			t.Error("the counts carry a blank evidence clause")
		}
	}
}

// TestHalvingChildrenCarryTheirOwnWork covers the cumulative work of the two operations
// the loop's proved bound was asked about: its condition and its one body assignment.
//
// Reasoning: the loop's proof established one exact count for each of those two
// operations and an unconditional Θ(1) bound for each, so each carries the per-execution
// cost taken over that count and in the very size the loop's counts are stated in. The
// exact count and the growth are asserted separately, because they are different facts:
// the halving step runs ⌊log₂ symbol⌋ times and grows as Θ(log₂ symbol), doing no work
// where the parameter starts at or below one, while the comparison runs ⌊log₂ symbol⌋ + 1
// times and grows as Θ(1 + log₂ symbol), never zero. Neither child carries the loop's
// setup, so the loop's own Θ(1 + log₂ symbol) is not restated in a child, and each stays
// Θ(1) per execution.
//
// The fixtures vary one thing at a time: both spellings of the halving, a method, a
// parameter that already owns the symbol, and a body the declaration lift refuses — where
// the local proof still stands.
func TestHalvingChildrenCarryTheirOwnWork(t *testing.T) {
	cases := map[string]struct {
		src string
		// guard is the source text of the condition expression.
		guard string
		// body is the source text of the loop's one body statement.
		body string
		// loop is the source text of the loop statement.
		loop   string
		name   string
		symbol string
	}{
		"the divide-assign spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			guard: "n > 1", body: "n /= 2", loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"the division spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n = n / 2
	}
	return n
}
`,
			guard: "n > 1", body: "n = n / 2", loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"the shift-assign spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 1
	}
	return n
}
`,
			guard: "n > 1", body: "n >>= 1", loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"the shift spelling": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n = n >> 1
	}
	return n
}
`,
			guard: "n > 1", body: "n = n >> 1", loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"a method": {
			src: `package demo

type box struct{ limit int }

func (b *box) Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			guard: "n > 1", body: "n /= 2", loop: "for n > 1 {", name: "n", symbol: "N",
		},
		"a parameter that already owns the symbol": {
			src: `package demo

func Halve(N int) int {
	for N > 1 {
		N /= 2
	}
	return N
}
`,
			guard: "N > 1", body: "N /= 2", loop: "for N > 1 {", name: "N", symbol: "M",
		},
		"a declaration the lift refuses": {
			src: `package demo

func Halve(n int) int {
	n = 4
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			guard: "n > 1", body: "n /= 2", loop: "for n > 1 {", name: "n", symbol: "N",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			loop := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.loop)
			if loop == nil {
				t.Fatalf("no statement result begins with %q", testCase.loop)
			}
			guard := findResult(t, report, testCase.src, analysis.TargetExpression, testCase.guard)
			if guard == nil {
				t.Fatalf("no expression result begins with %q", testCase.guard)
			}
			body := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.body)
			if body == nil {
				t.Fatalf("no statement result begins with %q", testCase.body)
			}
			checkChildWork(t, guard, loop, "1 + log₂ "+testCase.symbol, "⌊log₂ "+testCase.symbol+"⌋ + 1")
			checkChildWork(t, body, loop, "log₂ "+testCase.symbol, "⌊log₂ "+testCase.symbol+"⌋")

			// Nothing else in the file carries a record: the loop keeps its own bound
			// and its own two counts, the enclosing declaration carries nothing, and a
			// subexpression of the guard is a different node from the guard itself.
			if loop.Cumulative != nil {
				t.Errorf("the loop carries a cumulative record: %+v", *loop.Cumulative)
			}
			for i, result := range report.Results {
				if result.Cumulative != nil && &report.Results[i] != guard && &report.Results[i] != body {
					t.Errorf("result %d (%s line %d) carries a cumulative record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
		})
	}
}

// TestHalvingChildrenCarryWorkNowhereElse covers the refusals: a loop whose time the
// rules did not prove states no per-entry work for its guard or its body.
//
// Reasoning: a record rests on the loop's proved bound as much as on its counts, and the
// bound is proved only where the guard comparison and the one halving step each carry an
// established unconditional Θ(1) bound. Every fixture below is a loop the rule refuses,
// exactly as TestHalvingCountsAreRefusedForUnsupportedShapes lists them, and in each of
// them no result in the whole file carries a record.
func TestHalvingChildrenCarryWorkNowhereElse(t *testing.T) {
	cases := map[string]string{
		"a body with a second statement": `package demo

func Halve(n int) int {
	step := 0
	for n > 1 {
		n /= 2
		step++
	}
	return step + n
}
`,
		"a loop inside a function literal": `package demo

func Halve(n int) int {
	run := func() int {
		for n > 1 {
			n /= 2
		}
		return n
	}
	return run()
}
`,
		"a loop inside a conditional": `package demo

func Halve(n int) int {
	if n > 1 {
		for n > 1 {
			n /= 2
		}
	}
	return n
}
`,
		"a shift by a different count": `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 2
	}
	return n
}
`,
		"a guard against a name": `package demo

var limit = 1

func Halve(n int) int {
	for n > limit {
		n /= 2
	}
	return n
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for i, result := range report.Results {
				if result.Cumulative != nil {
					t.Errorf("result %d (%s line %d) carries a record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
		})
	}
}

// checkChildWork asserts one halving loop child's cumulative record against that loop,
// in the growth it adds up to and the exact number of times it runs, which are two
// different facts.
func checkChildWork(t *testing.T, child *analysis.Result, loop *analysis.Result, growth, count string) {
	t.Helper()
	cumulative := child.Cumulative
	if cumulative == nil {
		t.Fatal("the loop's child carries no cumulative record")
	}
	if cumulative.Kind != analysis.Theta {
		t.Errorf("kind = %v, want the tight relation", cumulative.Kind)
	}
	if cumulative.Expression != growth {
		t.Errorf("expression = %q, want the growth %q", cumulative.Expression, growth)
	}
	if cumulative.Count != count {
		t.Errorf("count = %q, want the exact count %q", cumulative.Count, count)
	}
	if cumulative.Count == cumulative.Expression {
		t.Error("the record states the exact count as the growth")
	}
	if cumulative.Certainty != analysis.CertaintyEstablished {
		t.Errorf("certainty = %v, want established", cumulative.Certainty)
	}
	if cumulative.Over != analysis.CumulativeHalving {
		t.Errorf("over = %v, want the halving kind", cumulative.Over)
	}
	if cumulative.Scope != "one entry into the enclosing halving loop" {
		t.Errorf("scope = %q", cumulative.Scope)
	}
	if want := loop.Target.Range.Start.Line; cumulative.Loop != want {
		t.Errorf("the record names the loop at line %d, want the enclosing one at line %d",
			cumulative.Loop, want)
	}
	if len(cumulative.Evidence) == 0 {
		t.Error("the record carries no evidence")
	}
	for _, clause := range cumulative.Evidence {
		if strings.TrimSpace(clause) == "" {
			t.Error("the record carries a blank evidence clause")
		}
	}
	if loop.Halving == nil {
		t.Fatal("the loop carries no counts to state the size in")
	}
	if cumulative.Dimension != loop.Halving.Dimension {
		t.Errorf("dimension %+v differs from the loop's %+v", cumulative.Dimension, loop.Halving.Dimension)
	}
	// The child keeps its own per-execution bound and carries no size of its own, so
	// the cumulative figure is a second quantity and never a replacement for it.
	if !child.Supported() || child.Time.Growth != analysis.GrowthConstant || child.Time.Expression != "1" {
		t.Errorf("the child's own bound changed: %s", describeBound(*child))
	}
	if child.Time.Dimension != (analysis.Dimension{}) {
		t.Errorf("the child's own bound carries a size: %+v", child.Time.Dimension)
	}
}

// TestHalvingRefusalsKeepTheLoopFact states the boundary the refusals leave: a
// declaration that does not lift still reports the loop's own proved bound, so a
// refusal is a statement about the composition and never about the loop.
func TestHalvingRefusalsKeepTheLoopFact(t *testing.T) {
	const src = `package demo

func Halve(n int) int {
	n = 4
	for n > 1 {
		n /= 2
	}
	return n
}
`
	report, _ := analyzeSource(t, src)
	declaration := onlyFunction(t, report)
	if declaration.Time.Growth == analysis.GrowthLogarithmic {
		t.Errorf("a body with a preceding reassignment lifts a logarithmic bound: %s",
			describeBound(*declaration))
	}
	loop := findResult(t, report, src, analysis.TargetStatement, "for n > 1 {")
	if loop == nil {
		t.Fatal("no statement result begins with the loop")
	}
	if loop.Time.Growth != analysis.GrowthLogarithmic {
		t.Errorf("the loop lost its proved bound: %s", describeBound(*loop))
	}
	if loop.Halving == nil {
		t.Error("the loop lost its counts")
	}
}

// TestHalvingTimeEvidenceStatesTheRealCounts covers the reasoning behind the loop's own
// logarithmic bound: the counts it reasons from have to be the counts the loop really
// performs.
//
// Reasoning: the bound is one unit per comparison and one per halving summed over those
// counts, so the evidence has to state ⌊log₂ N⌋ halvings and ⌊log₂ N⌋ + 1 comparisons,
// the last comparison failing. Restating the size itself as the count would describe a
// linear loop and contradict the exact counts and the bound printed beside it, so with
// the two floor formulas set aside no clause may carry the size symbol on its own. The
// cost clause has to name the unit-cost model and to keep the growth in the numeric
// value at entry rather than in machine time.
func TestHalvingTimeEvidenceStatesTheRealCounts(t *testing.T) {
	cases := map[string]struct {
		src    string
		name   string
		symbol string
	}{
		"an ordinary parameter": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			name: "n", symbol: "N",
		},
		"a parameter that already owns the symbol": {
			src: `package demo

func Halve(N int) int {
	for N > 1 {
		N /= 2
	}
	return N
}
`,
			name: "N", symbol: "M",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			loop := findResult(t, report, testCase.src, analysis.TargetStatement,
				"for "+testCase.name+" > 1 {")
			if loop == nil {
				t.Fatal("no statement result begins with the loop")
			}
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("the loop reports growth %d (%s)", loop.Time.Growth, describeBound(*loop))
			}
			if len(loop.Time.Evidence) == 0 {
				t.Fatal("the loop's bound carries no evidence")
			}
			joined := strings.Join(loop.Time.Evidence, "\n")
			for _, count := range []string{
				"⌊log₂ " + testCase.symbol + "⌋ halvings",
				"⌊log₂ " + testCase.symbol + "⌋ + 1 comparisons",
			} {
				if !strings.Contains(joined, count) {
					t.Errorf("the time evidence does not state the real count %q: %s", count, joined)
				}
			}
			// With the formulas set aside, the size symbol must appear nowhere: a bare
			// symbol used as the count is the linear reading this evidence has to avoid.
			bare := regexp.MustCompile(`\b` + testCase.symbol + `\b`)
			setAside := strings.ReplaceAll(joined, "⌊log₂ "+testCase.symbol+"⌋", "")
			if bare.MatchString(setAside) {
				t.Errorf("the time evidence states the size %q as a count: %s", testCase.symbol, joined)
			}
			if !regexp.MustCompile(`(?i)fai[lm]`).MatchString(joined) {
				t.Error("the time evidence does not say the final comparison fails")
			}
			if !strings.Contains(joined, "unit-cost") {
				t.Error("the time evidence does not name the unit-cost model")
			}
			if !strings.Contains(joined, "numeric value") {
				t.Error("the time evidence does not state that the growth is in the numeric value")
			}
		})
	}
}

func TestCounterHalvingLoopIsProved(t *testing.T) {
	cases := map[string]struct {
		src       string
		body      string
		name      string
		symbol    string
		increment string
	}{
		"the divide-assign spelling": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n /= 2
		count++
	}
	return count
}
`,
			body: "n /= 2", name: "n", symbol: "N",
		},
		"the division spelling": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n = n / 2
		count++
	}
	return count
}
`,
			body: "n = n / 2", name: "n", symbol: "N",
		},
		"the shift-assign spelling": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n >>= 1
		count++
	}
	return count
}
`,
			body: "n >>= 1", name: "n", symbol: "N",
		},
		"the shift spelling": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n = n >> 1
		count++
	}
	return count
}
`,
			body: "n = n >> 1", name: "n", symbol: "N",
		},
		"the increment first, divided": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		count++
		n /= 2
	}
	return count
}
`,
			body: "n /= 2", name: "n", symbol: "N",
		},
		"the increment first, divided explicitly": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		count++
		n = n / 2
	}
	return count
}
`,
			body: "n = n / 2", name: "n", symbol: "N",
		},
		"the increment first, shifted": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		count++
		n >>= 1
	}
	return count
}
`,
			body: "n >>= 1", name: "n", symbol: "N",
		},
		"the increment first, shifted explicitly": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		count++
		n = n >> 1
	}
	return count
}
`,
			body: "n = n >> 1", name: "n", symbol: "N",
		},
		"the add-assign increment": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n /= 2
		count += 1
	}
	return count
}
`,
			body: "n /= 2", name: "n", symbol: "N", increment: "count += 1",
		},
		"the sum increment, halved first": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n >>= 1
		count = count + 1
	}
	return count
}
`,
			body: "n >>= 1", name: "n", symbol: "N", increment: "count = count + 1",
		},
		"the reversed sum, incremented first": {
			src: `package demo

func Depth(n int) int {
	steps := 0
	for n > 1 {
		steps = 1 + steps
		n >>= 1
	}
	return steps
}
`,
			body: "n >>= 1", name: "n", symbol: "N", increment: "steps = 1 + steps",
		},
		"a parameter that already owns the symbol": {
			src: `package demo

func Depth(N int) int {
	count := 0
	for N > 1 {
		N /= 2
		count++
	}
	return count
}
`,
			body: "N /= 2", name: "N", symbol: "M",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("%s reports growth %d (%s), want the logarithmic class", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
			if want := "1 + log₂ " + testCase.symbol; declaration.Time.Expression != want {
				t.Errorf("%s: expression = %q, want %q", name, declaration.Time.Expression, want)
			}
			if want := testCase.symbol + " = max(1, " + testCase.name + ")"; declaration.Time.Dimension.Definition !=
				want {
				t.Errorf("%s: dimension = %+v, want the definition %q", name, declaration.Time.Dimension, want)
			}
			if declaration.Time.Certainty != analysis.CertaintyEstablished ||
				len(declaration.Time.Assumptions) != 0 || len(declaration.Time.Evidence) == 0 {
				t.Errorf("%s: bound is not established with real evidence and no assumption: %+v", name,
					declaration.Time)
			}
			if !strings.Contains(declaration.Reason, "counter") {
				t.Errorf("reason %q does not name the counter the declaration zeroes", declaration.Reason)
			}
			if declaration.Trips != nil || declaration.Cumulative != nil || declaration.Halving != nil {
				t.Errorf("%s: the declaration carries a per-statement fact: %+v", name, declaration)
			}

			loop := findResult(t, report, testCase.src, analysis.TargetStatement,
				"for "+testCase.name+" > 1 {")
			if loop == nil {
				t.Fatal("no statement result begins with the loop")
			}
			checkHalving(t, *loop, testCase.name, testCase.symbol)
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s: the loop reports growth %d (%s)", name, loop.Time.Growth, describeBound(*loop))
			}
			if want := "1 + log₂ " + testCase.symbol; loop.Time.Expression != want {
				t.Errorf("%s: the loop's expression = %q, want %q", name, loop.Time.Expression, want)
			}
			if !strings.Contains(loop.Reason, "halving loop") {
				t.Errorf("the loop's reason %q does not name the halving loop", loop.Reason)
			}
			if !strings.Contains(loop.Reason, "counter") {
				t.Errorf("the loop's reason %q does not name the counter it increments", loop.Reason)
			}

			// Each of the loop's three operations states the work it performs over one
			// entry into it: the guard once more than the body ran, the halving and the
			// increment each exactly as often as the body ran.
			guard := findResult(t, report, testCase.src, analysis.TargetExpression, testCase.name+" > 1")
			halving := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.body)
			incrementText := testCase.increment
			if incrementText == "" {
				incrementText = "count++"
			}
			increment := findResult(t, report, testCase.src, analysis.TargetStatement, incrementText)
			if guard == nil || halving == nil || increment == nil {
				t.Fatalf("the loop's operations are not all reported: guard %v halving %v increment %v",
					guard != nil, halving != nil, increment != nil)
			}
			checkChildWork(t, guard, loop, "1 + log₂ "+testCase.symbol, "⌊log₂ "+testCase.symbol+"⌋ + 1")
			checkChildWork(t, halving, loop, "log₂ "+testCase.symbol, "⌊log₂ "+testCase.symbol+"⌋")
			checkChildWork(t, increment, loop, "log₂ "+testCase.symbol, "⌊log₂ "+testCase.symbol+"⌋")
			for i := range report.Results {
				result := &report.Results[i]
				if result.Cumulative != nil && result != guard && result != halving && result != increment {
					t.Errorf("result %d (%s line %d) carries a cumulative record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
		})
	}
}

// Change one feature at a time without weakening the evidence checks.
func TestCounterHalvingRefusals(t *testing.T) {
	const valid = `package demo
func Depth(n int) int {
	count := 0
	for n > 1 {
		n /= 2
		count++
	}
	return count
}
`
	change := func(old, replacement string) string {
		t.Helper()
		if strings.Count(valid, old) != 1 {
			t.Fatalf("invalid fixture replacement %q", old)
		}
		return strings.Replace(valid, old, replacement, 1)
	}
	cases := map[string]string{
		"nonzero start":        change("count := 0", "count := 1"),
		"decrement":            change("count++", "count--"),
		"stride two":           change("count++", "count += 2"),
		"summed by two":        change("count++", "count = count + 2"),
		"summed with itself":   change("count++", "count = count + count"),
		"two increments":       change("count++", "count++; count++"),
		"wrong target first":   change("n /= 2\n\t\tcount++", "n++\n\t\tn /= 2"),
		"wrong halving step":   change("n /= 2\n\t\tcount++", "count++\n\t\tn /= 3"),
		"wrong increment":      change("count++", "n++"),
		"extra work":           change("count++", "count++; _ = count"),
		"local":                change("n int) int {", "limit int) int { n := limit"),
		"initializer and post": change("for n > 1", "for i := 0; n > 1; i++"),
		"initializer":          change("for n > 1", "for n = 2; n > 1;"),
		"post":                 change("for n > 1", "for ; n > 1; n++"),
		"wrong return":         change("return count", "return n"),
		"computed return":      change("return count", "return count + n"),
		"receiver":             change("func Depth", "type depth struct{}\nfunc (d depth) Depth"),
		"generic":              change("Depth(n int) int", "Depth[T ~int](n T) int"),
		"floating point":       change("n int) int", "n float64) int"),
		"named result":         change("int {\n\tcount := 0", "(count int) { count = 0"),
		"closure":              change("count := 0", "run := func() int { count := 0") + "return run()\n}",
		"ill typed":            change("return count", "return count + undefinedName"),
		"sibling loop":         change("return count", "for count > 3 { count-- }; return count"),
		"wrong guard":          change("n > 1", "count > 1"),
		"wrong divisor":        change("n /= 2", "n /= 3"),
		"wrong operand":        change("n /= 2", "n = count / 2"),
		// The bare `var count int` prelude is admitted, so a near miss has to fail one
		// of its own checks. The last case converts on the way out, which keeps the
		// fixture well typed so the refusal rests on the counter's type alone.
		"var with an initializer": change("count := 0", "var count int = 0"),
		"var group":               change("count := 0", "var count, spare int; _ = spare"),
		"var of another type": strings.Replace(change("count := 0", "var count int32"),
			"return count", "return int(count)", 1),
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for i, result := range report.Results {
				if result.Halving != nil {
					t.Errorf("result %d (%s line %d) carries counts: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Halving)
				}
				if result.Cumulative != nil {
					t.Errorf("result %d (%s line %d) carries a cumulative record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
			if declaration := onlyFunction(t, report); declaration.Time.Growth == analysis.GrowthLogarithmic {
				t.Errorf("%s lifts a logarithmic bound: %s", name, describeBound(*declaration))
			}
			// A near miss of the counter shape states no storage record either.
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("%s: the %s result %q states a storage record %+v this shape does not prove",
						name, result.Kind, result.Name, *result.Space)
				}
			}
		})
	}
}

func TestCounterHalvingLeavesTheSiblingUnknown(t *testing.T) {
	const src = `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n /= 2
		count++
	}
	for count > 3 {
		count--
	}
	return count
}
`
	report, _ := analyzeSource(t, src)
	sibling := findResult(t, report, src, analysis.TargetStatement, "for count > 3 {")
	if sibling == nil {
		t.Fatal("no statement result begins with the sibling loop")
	}
	if !strings.Contains(sibling.Reason, "could not prove this loop's total cost") {
		t.Errorf("reason %q does not name the ordinary unknown for a loop", sibling.Reason)
	}
}

// The two clauses the halving rule adds to the shared storage facts, worded apart so
// each form names only the locals its own shape holds.
const (
	halvingPlainReuse   = "every halving reuses that same fixed-width int parameter in place"
	halvingCounterReuse = "every pass reuses that same fixed-width int parameter and counter in place"
)

// TestHalvingDeclarationStatesConstantLogicalSpace covers the two constant storage
// measures each halving shape states for its own declaration, and the shapes that keep
// the lifted time bound without stating one.
//
// Reasoning: each pass updates the declaration's own fixed-width locals in place, and
// the closing return hands back the parameter, an integer literal, or — in the counting
// form — the counter, so the result is one fixed-width scalar. An entry the guard
// admits zero times changes the counts and the work, never the storage. The storage
// claim is the narrower one, so a signature or result it was not proved against keeps
// the time bound and states no record.
func TestHalvingDeclarationStatesConstantLogicalSpace(t *testing.T) {
	states := map[string]struct{ decl, declaration, reuse string }{
		"the plain form": {
			decl:        "func Halve(n int) int { for n > 1 { n /= 2 }; return n }",
			declaration: "func Halve", reuse: halvingPlainReuse,
		},
		"the shift spelling": {
			decl:        "func Halve(n int) int { for n > 1 { n >>= 1 }; return n }",
			declaration: "func Halve", reuse: halvingPlainReuse,
		},
		"a closing return of an integer literal": {
			decl:        "func Halve(n int) int { for n > 1 { n /= 2 }; return 1 }",
			declaration: "func Halve", reuse: halvingPlainReuse,
		},
		"a threshold whose body may run zero times": {
			decl:        "func Halve(n int) int { for n >= 2 { n /= 2 }; return n }",
			declaration: "func Halve", reuse: halvingPlainReuse,
		},
		"the counter form": {
			decl:        "func Halves(n int) int { steps := 0; for n > 1 { n /= 2; steps++ }; return steps }",
			declaration: "func Halves",
			reuse:       halvingCounterReuse,
		},
		"the counter form declared with a bare var": {
			decl:        "func Halves(n int) int { var steps int; for n > 1 { n /= 2; steps++ }; return steps }",
			declaration: "func Halves",
			reuse:       halvingCounterReuse,
		},
	}
	for name, testCase := range states {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+testCase.decl)
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("%s: growth %d (%s), want the logarithmic class", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
			requireLoopReuseSpace(t, testCase.declaration, declaration.Space, testCase.reuse)
			// The record names the locals this shape holds and nothing the other form's.
			joined := strings.Join(declaration.Space.Evidence, "\n")
			if testCase.reuse == halvingCounterReuse && strings.Contains(joined, "integer literal") {
				t.Errorf("%s: the counter form's clause describes a return of a literal: %q", name, joined)
			}
			if testCase.reuse == halvingPlainReuse && strings.Contains(joined, "counter") {
				t.Errorf("%s: the plain form's clause names a counter the shape does not hold: %q", name, joined)
			}
			// The record belongs to the invocation of the declaration alone.
			withoutSpace := *declaration
			withoutSpace.Space = nil
			if carriesAForeignFact(withoutSpace) {
				t.Errorf("%s: the declaration carries a fact this proof does not establish: halving=%v "+
					"trips=%v cumulative=%v", name, declaration.Halving, declaration.Trips, declaration.Cumulative)
			}
			for _, result := range report.Results {
				if result.Target != declaration.Target && result.Space != nil {
					t.Errorf("%s: the result at %v carries a storage record %+v the proof attaches to the "+
						"declaration alone", name, result.Target.Range.Start, *result.Space)
				}
			}
		})
	}

	// Each of these lifts the same logarithmic time bound and holds too little of the
	// shape for the storage claim.
	timeOnly := map[string]string{
		"a second parameter": "func Halve(n int, m int) int { for n > 1 { n /= 2 }; return n }",
		"a named result":     "func Halve(n int) (result int) { for n > 1 { n /= 2 }; return n }",
		"a receiver": "type box struct{ limit int }\n\n" +
			"func (b *box) Halve(n int) int { for n > 1 { n /= 2 }; return n }",
		"a parameter wider than plain int": "func Halve(n uint64) uint64 { for n > 1 { n /= 2 }; return n }",
		"no closing return":                "func Halve(n int) { for n > 1 { n /= 2 } }",
	}
	for name, decl := range timeOnly {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, "package demo\n\n"+decl)
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("%s: growth %d (%s), want the lifted logarithmic time bound", name,
					declaration.Time.Growth, describeBound(*declaration))
			}
			for _, result := range report.Results {
				if result.Space != nil {
					t.Errorf("%s: the %s result %q states a storage record %+v this shape does not prove",
						name, result.Kind, result.Name, *result.Space)
				}
			}
		})
	}
}

// TestPlainHalvingOutputIsUnchanged pins the wording the counter form did not touch:
// the plain form's loop reason, its two counts' evidence and its bound's evidence are
// the same text they were before, clause for clause.
func TestPlainHalvingOutputIsUnchanged(t *testing.T) {
	const src = `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`
	report, _ := analyzeSource(t, src)
	loop := findResult(t, report, src, analysis.TargetStatement, "for n > 1 {")
	if loop == nil {
		t.Fatal("no statement result begins with the loop")
	}
	if want := "the inclusive cost of this halving loop is Θ(1 + log₂ N): one fixed setup, then one condition " +
		"evaluation and one halving step per body entry, both at unit cost, where N = max(1, n)"; loop.Reason !=
		want {
		t.Errorf("the loop's reason =\n%q\nwant\n%q", loop.Reason, want)
	}
	wantCounts := []string{
		"the loop is a direct statement of a non-generic function declaration's own body, so every statement " +
			"of that body belongs to one invocation and none of them is shared",
		"the loop tests that declaration's own fixed-width integer parameter above the integer literal 1 and " +
			"its one body statement halves the very same parameter by the integer literal 2, matched by the " +
			"checker's own object identity on every reference and never by name",
		"integer division by 2 on a value above 1 strictly decreases it and reaches 1, where the guard fails, " +
			"so the body runs ⌊log₂ N⌋ times per entry into this loop",
		"the guard is evaluated once before every body entry and once more when it fails, so its evaluation " +
			"count is exactly ⌊log₂ N⌋ + 1, one more than the body count",
		"N = max(1, n) is a mathematical definition taking the value that parameter held when the loop was " +
			"entered — which a statement before the loop may already have changed — clamped from below at 1, " +
			"so N is that entry value only where it was already at least 1; it is not a call this analysis or " +
			"the loop performs, and a value at or below 1 gives zero body entries and one guard evaluation",
		"the checker reported no problem anywhere in the enclosing declaration, so its evidence is complete " +
			"rather than partly missing",
	}
	if loop.Halving == nil {
		t.Fatal("the loop carries no counts")
	}
	for index, clause := range wantCounts {
		if index >= len(loop.Halving.Evidence) {
			t.Fatalf("the counts hold %d clauses, want %d", len(loop.Halving.Evidence), len(wantCounts))
		}
		if loop.Halving.Evidence[index] != clause {
			t.Errorf("count evidence %d =\n%q\nwant\n%q", index, loop.Halving.Evidence[index], clause)
		}
	}
	wantTime := []string{
		"the loop performs ⌊log₂ N⌋ halvings and ⌊log₂ N⌋ + 1 comparisons per entry into it, the last " +
			"comparison failing and ending the loop",
		"the condition is one comparison of that declaration's own fixed-width integer parameter against the " +
			"integer literal 1, and the one body statement is the halving of that same parameter by the " +
			"integer literal 2, and each carries an established unconditional Θ(1) bound with real evidence " +
			"and no assumption",
		"each comparison and each division is constant time under the unit-cost integer model, so the bound is " +
			"one unit per comparison and one unit per halving summed over those two counts, plus the loop's " +
			"fixed setup",
		"at a size of one the body is never entered, the single comparison is evaluated once and fails, and " +
			"that one guard is what the 1 in the bound counts",
		"growth is measured in the numeric value the parameter held at entry, not in the length of an encoding " +
			"of it and not in the machine time of the operations, and the width of the Go type limits the " +
			"values that parameter can hold",
	}
	if len(loop.Time.Evidence) != len(wantTime) {
		t.Fatalf("the bound holds %d evidence clauses, want %d", len(loop.Time.Evidence), len(wantTime))
	}
	for index, clause := range wantTime {
		if loop.Time.Evidence[index] != clause {
			t.Errorf("time evidence %d =\n%q\nwant\n%q", index, loop.Time.Evidence[index], clause)
		}
	}
}

// TestHalvingEvidenceNamesTheOperationItPerforms covers the one thing the halving
// spellings differ in: the wording of the evidence. The loop's counts and its bound
// each name the operation the source really performs — the division by the integer
// literal two, or the right shift by one place — and neither names the other, because
// a halving loop carries only one of them.
//
// Reasoning: the guard admits only values at least two, and on such a value a right
// shift of one place is the floor of half of it: still at least one, strictly smaller,
// and reaching one where the guard fails. So the loop performs the same ⌊log₂ N⌋ body
// entries and one guard evaluation more whatever the spelling, and the same declaration
// lift follows the operation the loop proved. The counts, lift, children and counter
// tables above already assert those facts for every spelling, so this table asserts
// only the wording each kind of evidence carries, and pins the established loop and
// declaration growth for the unsigned and named-type widths too.
func TestHalvingEvidenceNamesTheOperationItPerforms(t *testing.T) {
	cases := map[string]struct {
		src   string
		shift bool
	}{
		"a plain division": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
		},
		"a plain right shift": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 1
	}
	return n
}
`,
			shift: true,
		},
		"a counter division": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n /= 2
		count++
	}
	return count
}
`,
		},
		"a counter right shift": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n >>= 1
		count++
	}
	return count
}
`,
			shift: true,
		},
		"an unsigned width, shifted into an assignment": {
			src: `package demo

func Halve(n uint8) uint8 {
	for n > 1 {
		n = n >> 1
	}
	return n
}
`,
			shift: true,
		},
		"a named integer type, shifted": {
			src: `package demo

type count int

func Halve(n count) count {
	for n > 1 {
		n >>= 1
	}
	return n
}
`,
			shift: true,
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			loop := findResult(t, report, testCase.src, analysis.TargetStatement, "for n > 1 {")
			if loop == nil {
				t.Fatal("no statement result begins with the loop")
			}
			checkHalving(t, *loop, "n", "N")
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("the loop reports growth %d (%s)", loop.Time.Growth, describeBound(*loop))
			}
			if want := "1 + log₂ N"; loop.Time.Expression != want {
				t.Errorf("expression = %q, want %q", loop.Time.Expression, want)
			}
			// The counts' evidence and the bound's evidence each name the operation
			// the source performs, and neither names the other operation.
			by, performs, other := "by the integer literal 2", "division", "right shift"
			if testCase.shift {
				by, performs, other = "by a right shift of 1 place", "right shift", "division"
			}
			counts := strings.Join(loop.Halving.Evidence, "\n")
			if !strings.Contains(counts, by) {
				t.Errorf("the counts' evidence does not name the halving: %s", counts)
			}
			if stated := strings.ToLower(counts); strings.Contains(stated, other) {
				t.Errorf("the counts' evidence names a %s the loop does not perform: %s", other, counts)
			}
			bound := strings.Join(loop.Time.Evidence, "\n")
			if !strings.Contains(bound, performs) {
				t.Errorf("the bound's evidence does not name the %s: %s", performs, bound)
			}
			if stated := strings.ToLower(bound); strings.Contains(stated, other) {
				t.Errorf("the bound's evidence names a %s the loop does not perform: %s", other, bound)
			}
			// The lift is a claim about the loop's bound, so it follows the operation
			// the loop proved and not the spelling or the width it was written with.
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s does not lift a logarithmic bound: %s", name, describeBound(*declaration))
			}
		})
	}
}

// TestHalvingShiftRefusals covers the near misses the shift spellings leave.
//
// Reasoning: the shift form is admitted on exactly the facts the division form rests on —
// a direct statement of one non-generic declaration's own body, a guard above the literal
// one over the declaration's own fixed-width integer parameter, and a body whose single
// statement shifts that same parameter right by the literal one. Each fixture breaks one
// of those. A left shift grows the value; a shift by zero, two or a variable does not
// halve it; a shift of or into another variable, and a shift of a shadowed parameter,
// count a different quantity; a name that denotes one is not the literal token; a
// non-integer or ill-typed parameter states no width the counts could follow from; and
// in the counter form an increment that writes the parameter rather than the counter, or
// a halving step by a different literal, is refused whatever the order of the two
// statements. Each fixture refuses the loop itself, so the loop and the declaration both
// stay unknown rather than reporting some other growth.
func TestHalvingShiftRefusals(t *testing.T) {
	const plain = `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 1
	}
	return n
}
`
	const counted = `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n >>= 1
		count++
	}
	return count
}
`
	change := func(fixture, old, replacement string) string {
		t.Helper()
		if strings.Count(fixture, old) != 1 {
			t.Fatalf("invalid fixture replacement %q", old)
		}
		return strings.Replace(fixture, old, replacement, 1)
	}
	cases := map[string]string{
		"a left shift":              change(plain, "n >>= 1", "n <<= 1"),
		"an assigned left shift":    change(plain, "n >>= 1", "n = n << 1"),
		"a shift by zero":           change(plain, "n >>= 1", "n >>= 0"),
		"a shift by two":            change(plain, "n >>= 1", "n >>= 2"),
		"an assigned shift by two":  change(plain, "n >>= 1", "n = n >> 2"),
		"a guard on zero":           change(plain, "n > 1", "n > 0"),
		"a guard that is not above": change(plain, "n > 1", "n >= 1"),
		"a non-integer parameter":   change(plain, "n int) int", "n float64) float64"),
		"an ill-typed declaration":  change(plain, "return n", "return n + undefinedName"),
		"a shift by a variable": `package demo

func Halve(n int, places int) int {
	for n > 1 {
		n >>= places
	}
	return n
}
`,
		"a shift by a name that denotes one": `package demo

const places = 1

func Halve(n int) int {
	for n > 1 {
		n >>= places
	}
	return n
}
`,
		"a shift of another parameter": `package demo

func Halve(n int, m int) int {
	for n > 1 {
		n = m >> 1
	}
	return n
}
`,
		"a shift into another variable": `package demo

func Halve(n int, m int) int {
	for n > 1 {
		m >>= 1
	}
	return n + m
}
`,
		"a shadowed parameter": `package demo

func Halve(n int) int {
	for n := n; n > 1; {
		n >>= 1
	}
	return n
}
`,
		"a counter shifted the wrong way": change(counted, "n >>= 1", "n <<= 1"),
		"a counter shift by two":          change(counted, "n >>= 1", "n >>= 2"),
		"a counter guard on zero":         change(counted, "n > 1", "n > 0"),
		"the parameter incremented first": change(counted, "n >>= 1\n\t\tcount++", "n++\n\t\tn >>= 1"),
		"a counter's wrong halving step":  change(counted, "n >>= 1\n\t\tcount++", "count++\n\t\tn >>= 2"),
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for i, result := range report.Results {
				if result.Halving != nil {
					t.Errorf("result %d (%s line %d) carries counts: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Halving)
				}
				if result.Cumulative != nil {
					t.Errorf("result %d (%s line %d) carries a cumulative record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
			// The rule refuses the loop itself, so the loop and the declaration both
			// stay unknown rather than reporting some other growth class.
			if loop := findResult(t, report, src, analysis.TargetStatement, "for "); loop == nil {
				t.Error("no statement result begins with the loop")
			} else if loop.Time.Growth != analysis.GrowthNone {
				t.Errorf("%s: the loop reports growth %d (%s)", name, loop.Time.Growth, describeBound(*loop))
			}
			if declaration := onlyFunction(t, report); declaration.Time.Growth != analysis.GrowthNone {
				t.Errorf("%s: the declaration reports growth %d (%s)", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
		})
	}
}

// TestEquivalentGuardsStateTheSameCounts covers the four spellings one halving guard may
// be written in: `n > 1` and `1 < n`, which admit the values above the integer literal
// one, and `n >= 2` and `2 <= n`, which admit the values from the integer literal two up.
//
// Reasoning: both pairs admit exactly the same values, so on every value the body runs
// the same number of times and the guard is evaluated the same number of times. The two
// counts, the bound and the declaration lift therefore follow from what the guard admits
// and not from how it is spelled, while the evidence has to name the threshold the source
// really compares against — a guard written from two up is not a guard above one. The
// clamp and the value the loop stops at are the same in all four, because halving a
// fixed-width integer reaches one whatever else the guard admits above it.
func TestEquivalentGuardsStateTheSameCounts(t *testing.T) {
	cases := map[string]struct {
		src   string
		guard string
		body  string
		loop  string
		// phrase is how the counts' evidence has to relate the parameter to the guard.
		phrase string
		// threshold is the integer literal the guard compares the parameter against.
		threshold string
	}{
		"above one, divided": {
			src: `package demo

func Halve(n int) int {
	for n > 1 {
		n /= 2
	}
	return n
}
`,
			guard: "n > 1", body: "n /= 2", loop: "for n > 1 {",
			phrase: "above the integer literal 1", threshold: "1",
		},
		"above one, written the other way round": {
			src: `package demo

func Halve(n int) int {
	for 1 < n {
		n /= 2
	}
	return n
}
`,
			guard: "1 < n", body: "n /= 2", loop: "for 1 < n {",
			phrase: "above the integer literal 1", threshold: "1",
		},
		"from two up, divided": {
			src: `package demo

func Halve(n int) int {
	for n >= 2 {
		n /= 2
	}
	return n
}
`,
			guard: "n >= 2", body: "n /= 2", loop: "for n >= 2 {",
			phrase: "at least the integer literal 2", threshold: "2",
		},
		"from two up, written the other way round and shifted": {
			src: `package demo

func Halve(n int) int {
	for 2 <= n {
		n >>= 1
	}
	return n
}
`,
			guard: "2 <= n", body: "n >>= 1", loop: "for 2 <= n {",
			phrase: "at least the integer literal 2", threshold: "2",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			loop := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.loop)
			if loop == nil {
				t.Fatalf("no statement result begins with %q", testCase.loop)
			}
			checkHalving(t, *loop, "n", "N")
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("%s: the loop reports growth %d (%s)", name, loop.Time.Growth, describeBound(*loop))
			}
			if want := "1 + log₂ N"; loop.Time.Expression != want {
				t.Errorf("%s: expression = %q, want %q", name, loop.Time.Expression, want)
			}
			// The evidence names the guard the source really carries, and the size the
			// counts are stated in keeps the same clamp at one in every spelling.
			counts := strings.Join(loop.Halving.Evidence, "\n")
			if !strings.Contains(counts, testCase.phrase) {
				t.Errorf("%s: the counts' evidence does not state the guard: %s", name, counts)
			}
			if !strings.Contains(counts, "N = max(1, n)") ||
				!strings.Contains(counts, "clamped from below at 1") {
				t.Errorf("%s: the counts' evidence lost the clamp at one: %s", name, counts)
			}
			bound := strings.Join(loop.Time.Evidence, "\n")
			if want := "against the integer literal " + testCase.threshold; !strings.Contains(bound, want) {
				t.Errorf("%s: the bound's evidence does not compare against %q: %s", name, want, bound)
			}
			// The declaration lift and the guard's own work follow the spellings alike.
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s: the declaration reports growth %d (%s)", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
			guard := findResult(t, report, testCase.src, analysis.TargetExpression, testCase.guard)
			if guard == nil {
				t.Fatalf("no expression result begins with %q", testCase.guard)
			}
			checkChildWork(t, guard, loop, "1 + log₂ N", "⌊log₂ N⌋ + 1")
			body := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.body)
			if body == nil {
				t.Fatalf("no statement result begins with %q", testCase.body)
			}
			checkChildWork(t, body, loop, "log₂ N", "⌊log₂ N⌋")
		})
	}
}

// TestCountedHalvingAcceptsEveryGuardSpelling covers the counter form over the same four
// guards.
//
// Reasoning: the counter form's proof rests on the same guard rule the plain form uses,
// so a guard written from two up proves the same two counts there and the same inclusive
// bound over the declaration's own counter, and its evidence names that guard's own
// threshold rather than a literal the source does not carry.
func TestCountedHalvingAcceptsEveryGuardSpelling(t *testing.T) {
	cases := map[string]struct {
		src    string
		guard  string
		loop   string
		phrase string
	}{
		"above one, divided": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n > 1 {
		n /= 2
		count++
	}
	return count
}
`,
			guard: "n > 1", loop: "for n > 1 {", phrase: "above the integer literal 1",
		},
		"above one, written the other way round": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for 1 < n {
		n /= 2
		count++
	}
	return count
}
`,
			guard: "1 < n", loop: "for 1 < n {", phrase: "above the integer literal 1",
		},
		"from two up, divided": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for n >= 2 {
		n /= 2
		count++
	}
	return count
}
`,
			guard: "n >= 2", loop: "for n >= 2 {", phrase: "at least the integer literal 2",
		},
		"from two up, written the other way round and shifted": {
			src: `package demo

func Depth(n int) int {
	count := 0
	for 2 <= n {
		n >>= 1
		count++
	}
	return count
}
`,
			guard: "2 <= n", loop: "for 2 <= n {", phrase: "at least the integer literal 2",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			declaration := onlyFunction(t, report)
			if declaration.Time.Growth != analysis.GrowthLogarithmic {
				t.Fatalf("%s: the declaration reports growth %d (%s)", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
			if !strings.Contains(declaration.Reason, "counter") {
				t.Errorf("%s: reason %q does not name the counter the declaration zeroes", name,
					declaration.Reason)
			}
			loop := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.loop)
			if loop == nil {
				t.Fatalf("no statement result begins with %q", testCase.loop)
			}
			checkHalving(t, *loop, "n", "N")
			if loop.Time.Growth != analysis.GrowthLogarithmic {
				t.Errorf("%s: the loop reports growth %d (%s)", name, loop.Time.Growth, describeBound(*loop))
			}
			counts := strings.Join(loop.Halving.Evidence, "\n")
			if !strings.Contains(counts, testCase.phrase) {
				t.Errorf("%s: the counts' evidence does not state the guard: %s", name, counts)
			}
			if !strings.Contains(counts, "increments the declaration's own counter") {
				t.Errorf("%s: the counts' evidence does not name the counter: %s", name, counts)
			}
			guard := findResult(t, report, testCase.src, analysis.TargetExpression, testCase.guard)
			if guard == nil {
				t.Fatalf("no expression result begins with %q", testCase.guard)
			}
			checkChildWork(t, guard, loop, "1 + log₂ N", "⌊log₂ N⌋ + 1")
		})
	}
}

// TestHalvingGuardRefusals covers the near misses around the four admitted guards.
//
// Reasoning: the rule admits a guard over its own fixed-width integer parameter written
// above the integer literal one or from the integer literal two up, and nothing else. A
// guard reversed onto another literal, one that admits the value the loop stops at, one
// whose threshold is a name rather than the literal token, and one that guards a different
// parameter from the one the body halves each describe a different loop, so each states no
// counts, no record and no growth.
func TestHalvingGuardRefusals(t *testing.T) {
	cases := map[string]string{
		"a reversed guard on two": `package demo

func Halve(n int) int {
	for 2 < n {
		n /= 2
	}
	return n
}
`,
		"an inclusive guard on one": `package demo

func Halve(n int) int {
	for n >= 1 {
		n /= 2
	}
	return n
}
`,
		"a guard against a named constant": `package demo

const limit = 1

func Halve(n int) int {
	for n > limit {
		n /= 2
	}
	return n
}
`,
		"a guard on another parameter": `package demo

func Halve(n int, m int) int {
	for m >= 2 {
		n /= 2
	}
	return n + m
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, src)
			for i, result := range report.Results {
				if result.Halving != nil {
					t.Errorf("result %d (%s line %d) carries counts: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Halving)
				}
				if result.Cumulative != nil {
					t.Errorf("result %d (%s line %d) carries a cumulative record: %+v", i, result.Kind,
						result.Target.Range.Start.Line, *result.Cumulative)
				}
			}
			// The rule refuses the loop itself, so the loop and the declaration both
			// stay unknown rather than reporting some other growth class.
			if loop := findResult(t, report, src, analysis.TargetStatement, "for "); loop == nil {
				t.Error("no statement result begins with the loop")
			} else if loop.Time.Growth != analysis.GrowthNone {
				t.Errorf("%s: the loop reports growth %d (%s)", name, loop.Time.Growth, describeBound(*loop))
			}
			if declaration := onlyFunction(t, report); declaration.Time.Growth != analysis.GrowthNone {
				t.Errorf("%s: the declaration reports growth %d (%s)", name, declaration.Time.Growth,
					describeBound(*declaration))
			}
		})
	}
}
