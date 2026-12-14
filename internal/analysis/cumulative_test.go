package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// TestBodyWorkIsRecordedPerEntry covers the positive half of the cumulative record:
// every direct statement of one proved range body carries the work it performs over
// one entry into that loop.
//
// Reasoning: the loop's proof already established an exact body count and a Θ(1) bound
// for each statement of the body, so the record is that per-execution cost carried over
// the count — Θ(symbol), stated in the very dimension the loop's count and bound carry,
// and scoped to one entry into the loop and to nothing else. The first fixture is the
// canonical Sum. The others vary one thing at a time: a body with two statements, each
// of which gets its own record; a parameter that already owns the symbol n, so the
// record is stated in m; an unsupported wrapper, which refuses the declaration's lift
// and must not take the per-entry facts away with it; and two sequential loops over two
// different parameters, whose dimensions stay separate even though both are written in
// the same symbol.
//
// What is asserted is as much about absence as presence: the statement's own bound stays
// the established Θ(1) it was, and neither the loop, the enclosing declaration, a
// statement outside the body, nor an expression inside the body gains a record.
func TestBodyWorkIsRecordedPerEntry(t *testing.T) {
	cases := map[string]struct {
		src string
		// body is the source text of one direct statement of the loop's body.
		body string
		// loop is the source text of the range statement that holds it.
		loop string
		// name is the ranged parameter and symbol the size symbol the record uses.
		name   string
		symbol string
		// afterLoop is a statement of the body that the loop does not hold, which is
		// where the absence half of this test looks.
		afterLoop string
	}{
		"the canonical sum": {
			src: `package demo

func Sum(values []int) int {
	total := 0
	for _, v := range values {
		total += v
	}
	return total
}
`,
			body:      "total += v",
			loop:      "for _, v := range values {",
			name:      "values",
			symbol:    "n",
			afterLoop: "return total",
		},
		"two statements in one body": {
			src: `package demo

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
			body:      "second += v",
			loop:      "for _, v := range values {",
			name:      "values",
			symbol:    "n",
			afterLoop: "return first + second",
		},
		"a parameter that already owns the symbol": {
			src: `package demo

func Named(n []int) int {
	total := 0
	for _, v := range n {
		total += v
	}
	return total
}
`,
			body:      "total += v",
			loop:      "for _, v := range n {",
			name:      "n",
			symbol:    "m",
			afterLoop: "return total",
		},
		"an unsupported wrapper": {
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
			body:      "total += v",
			loop:      "for _, v := range values {",
			name:      "values",
			symbol:    "n",
			afterLoop: "total += helper(total)",
		},
		"two sequential loops over two parameters": {
			src: `package demo

func Both(values []int, other []int) int {
	first := 0
	second := 0
	for _, v := range values {
		first += v
	}
	for _, v := range other {
		second += v
	}
	return first + second
}
`,
			body:      "first += v",
			loop:      "for _, v := range values {",
			name:      "values",
			symbol:    "n",
			afterLoop: "return first + second",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			report, _ := analyzeSource(t, testCase.src)
			loop := findLoop(t, report, testCase.src, testCase.loop)
			body := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.body)
			if body == nil {
				t.Fatalf("no statement result begins with %q", testCase.body)
			}
			checkBodyWork(t, body, loop, testCase.name, testCase.symbol)

			// Nothing else in the file gains a record: the loop keeps its own bound,
			// the statement beside the loop is outside the body, and an expression is
			// not a statement the rules place in a body at all.
			if loop.Cumulative != nil {
				t.Errorf("the loop carries a cumulative record: %+v", *loop.Cumulative)
			}
			if after := findResult(t, report, testCase.src, analysis.TargetStatement, testCase.afterLoop); after == nil {
				t.Errorf("no statement result begins with %q", testCase.afterLoop)
			} else if after.Cumulative != nil {
				t.Errorf("a statement outside the body carries a record: %+v", *after.Cumulative)
			}
			// No declaration, closure, or expression carries one either: the record
			// belongs to a statement of a proved body and to nothing else.
			for i, result := range report.Results {
				switch result.Kind {
				case analysis.TargetFunction, analysis.TargetClosure, analysis.TargetExpression:
					if result.Cumulative != nil {
						t.Errorf("%s result %d carries a cumulative record: %+v", result.Kind, i,
							*result.Cumulative)
					}
				}
			}
		})
	}
}

// TestBodyWorkIsRecordedNowhereElse covers the refusals: a loop the rules did not prove
// states no per-entry work for anything.
//
// Reasoning: the record rests on two proofs at once — the loop's exact count and the
// Θ(1) bound of each of its statements — so it is refused wherever either is. A loop
// inside a function literal, a conditional, or another loop is not a direct statement of
// a declaration's own body; a loop whose body can end early has no proved count and no
// proved time; a slice of strings has no fixed-width element to bound; a generic
// declaration depends on type arguments this analysis does not see; and a declaration
// the checker reported a problem in has evidence that is partly missing. Each fixture
// below is one of those, and in every one of them no result in the whole file carries a
// record.
func TestBodyWorkIsRecordedNowhereElse(t *testing.T) {
	cases := map[string]string{
		"a loop inside a function literal": `package demo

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
		"a loop inside a conditional": `package demo

func Guarded(values []int) int {
	total := 0
	if len(values) > 0 {
		for _, v := range values {
			total += v
		}
	}
	return total
}
`,
		"a body that can end early": `package demo

func Skipped(values []int) int {
	total := 0
	for _, v := range values {
		if v == 0 {
			continue
		}
		total += v
	}
	return total
}
`,
		"a loop over a non-scalar slice": `package demo

func Names(values []string) int {
	total := 0
	for _, v := range values {
		total++
	}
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
		"a loop inside another loop": `package demo

func Nested(values []int, other []int) int {
	total := 0
	for _, v := range values {
		for _, w := range other {
			total += v + w
		}
	}
	return total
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

// checkBodyWork asserts one direct statement's cumulative record against the loop that
// holds it.
func checkBodyWork(t *testing.T, body *analysis.Result, loop analysis.Result, name, symbol string) {
	t.Helper()
	cumulative := body.Cumulative
	if cumulative == nil {
		t.Fatal("the body statement carries no cumulative record")
	}
	if cumulative.Kind != analysis.Theta {
		t.Errorf("kind = %v, want the tight relation", cumulative.Kind)
	}
	if cumulative.Expression != symbol {
		t.Errorf("expression = %q, want %q", cumulative.Expression, symbol)
	}
	if cumulative.Certainty != analysis.CertaintyEstablished {
		t.Errorf("certainty = %v, want established", cumulative.Certainty)
	}
	if cumulative.Scope != "one entry into the enclosing range loop" {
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
	if got := cumulative.Dimension.Definition; got != symbol+" = len("+name+")" {
		t.Errorf("dimension = %+v, want the definition of %s", cumulative.Dimension, name)
	}
	// The record states the size in the very dimension the loop's own count and bound
	// carry, so one letter never names two sizes across the three.
	if loop.Trips == nil || cumulative.Dimension != loop.Trips.Dimension {
		t.Errorf("dimension %+v differs from the loop's %+v", cumulative.Dimension, loop.Trips)
	}
	// The statement's own result is untouched: still the per-execution bound, still
	// constant, and still carrying no size of its own.
	if !body.Supported() || body.Time.Growth != analysis.GrowthConstant || body.Time.Expression != "1" {
		t.Errorf("the statement's own bound changed: %s", describeBound(*body))
	}
	if body.Time.Dimension != (analysis.Dimension{}) {
		t.Errorf("the statement's own bound carries a size: %+v", body.Time.Dimension)
	}
	if body.Trips != nil {
		t.Error("the statement carries a body count, which belongs to the loop")
	}
}
