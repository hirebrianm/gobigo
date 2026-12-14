package analysis_test

import (
	"fmt"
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
		"a shift instead of a division": `package demo

func Halve(n int) int {
	for n > 1 {
		n >>= 1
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
		"a guard written the other way round": `package demo

func Halve(n int) int {
	for 1 < n {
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
	return total
}
`
	report, _ := analyzeSource(t, src)
	loop := findResult(t, report, src, analysis.TargetStatement, "for i := 0; i < n; i++ {")
	if loop == nil {
		t.Fatal("no statement result begins with the loop")
	}
	if !strings.Contains(loop.Reason, "loops are not supported") {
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
// hand, over the values a reader would reason about: zero, one, the neighbours of a
// power of two, and the extremes of an integer width.
//
// Reasoning: N is the maximum of one and the value at loop entry. Running the
// canonical loop over that value counts its body entries with integer division alone,
// and that count is the number of halvings until the value reaches one, which is
// ⌊log₂ N⌋. The guard runs once before every entry and once more when it fails, so
// it runs exactly one more time than the body did — including at zero and one, where
// the body never runs and the guard still runs once. No floating-point logarithm is
// involved on either side.
func TestTheCountsMatchTheLoopTheyDescribe(t *testing.T) {
	cases := []struct {
		entry  int64
		body   int
		guards int
	}{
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
