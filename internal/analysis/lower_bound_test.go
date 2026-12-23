package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// lowerBoundFixture is the canonical half-open lower-bound search, with each case's
// substitutions applied in order.
func lowerBoundFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Position(xs []int, key int) int {
	lo, hi := 0, len(xs)
	for lo < hi {
		m := lo + (hi-lo)/2
		if xs[m] < key {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

func TestLowerBoundTime(t *testing.T) {
	const collision = `package demo
func Position(n []int, m int) int {
	N, M := 0, len(n)
	for N < M {
		k := N + (M-N)/2
		if n[k] < m { N = k + 1 } else { M = k }
	}
	return N
}
`
	for _, tc := range []struct{ src, parameter, symbol string }{
		{lowerBoundFixture(), "xs", "n"},
		{collision, "n", "L"},
	} {
		t.Run(tc.symbol, func(t *testing.T) {
			checkIntervalSearch(t, tc.src, tc.parameter, tc.symbol, "empty slice", "floor(w/2)", "floor((w-1)/2)", "equal keys")
		})
	}
}

func checkIntervalSearch(t *testing.T, src, parameter, symbol string, terms ...string) analysis.Report {
	t.Helper()
	report, _ := analyzeSource(t, src)
	decl := resultAt(t, report, src, "func ")
	loop := resultAt(t, report, src, "for ")
	want := analysis.Dimension{Name: parameter, Symbol: symbol,
		Definition: symbol + " = len(" + parameter + ")"}
	for _, r := range []analysis.Result{decl, loop} {
		b := r.Time
		if report.IllTyped || !b.ValidIntervalSearchTime() || b.Dimension != want ||
			b.Expression != "1 + log₂(1 + "+symbol+")" || b.Assumptions[0] != scanLenPrecondition {
			t.Fatalf("unexpected search bound:\n%s", dumpResults(report))
		}
		evidence := strings.Join(b.Evidence, " ")
		for _, term := range terms {
			if !strings.Contains(evidence, term) {
				t.Errorf("missing %q in %s", term, evidence)
			}
		}
		if strings.Contains(evidence, "setup") != (r.Kind == analysis.TargetFunction) || (r.Kind == analysis.TargetStatement && strings.Contains(evidence, "return")) {
			t.Errorf("wrong scope for %s: %s", r.Kind, evidence)
		}
	}
	if &decl.Time.Evidence[0] == &loop.Time.Evidence[0] || &decl.Time.Assumptions[0] == &loop.Time.Assumptions[0] {
		t.Error("the loop and declaration share mutable proof data")
	}
	for _, r := range report.Results {
		if carriesAForeignFact(r) || (r.Time.Growth == analysis.GrowthLogarithmic &&
			r.Target != decl.Target && r.Target != loop.Target) {
			t.Errorf("unexpected result:\n%s", dumpResults(report))
		}
	}
	return report
}

// checkRefusesSource asserts that a refused fixture stays well typed and that no
// result carries a logarithmic bound.
func checkRefusesSource(t *testing.T, src string) {
	t.Helper()
	report, _ := analyzeSource(t, src)
	if report.IllTyped {
		t.Fatalf("the fixture does not type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Time.Growth == analysis.GrowthLogarithmic {
			t.Errorf("a %s carries a logarithmic bound:\n%s", result.Kind, dumpResults(report))
		}
	}
}

const peakSource = `package demo

func Peak(samples []int) int {
	left, right := 0, len(samples)-1
	for left < right {
		center := left + (right-left)/2
		if samples[center] < samples[center+1] {
			left = center + 1
		} else {
			right = center
		}
	}
	return left
}
`

func TestPeakTime(t *testing.T) {
	for _, tc := range []struct{ src, param, symbol string }{
		{peakSource, "samples", "n"},
		{strings.NewReplacer("samples", "n", "left", "m", "right", "N", "center", "M").Replace(peakSource), "n", "k"},
	} {
		checkIntervalSearch(t, tc.src, tc.param, tc.symbol, "floor(w/2)", "ceil(w/2)", "constant work", "without indexing")
	}
}

func TestPeakRefusesNeighbouringShapes(t *testing.T) {
	for _, tc := range []struct{ name, old, new string }{
		{"open endpoint", "len(samples)-1", "len(samples)"},
		{"another slice", "samples[center+1]", "extra[center+1]"},
		{"subtraction", "center+1", "center-1"},
		{"other index", "center+1", "left+1"},
		{"non-index", "samples[center+1]", "right"},
		{"wrong comparison", "samples[center] <", "samples[center] <="},
		{"two parameters", "samples []int", "samples []int, key int"},
		{"alias", "samples []int", "samples Values"},
		{"successor", "samples[center+1]", "samples[center+2]"},
		{"guard", "for left < right", "for left <= right"},
		{"shrink", "right = center", "right = center - 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(peakSource, tc.old, tc.new, 1)
			src = strings.Replace(src, "package demo", "package demo\nvar extra []int\ntype Values = []int", 1)
			report, _ := analyzeSource(t, src)
			if report.IllTyped {
				t.Fatalf("fixture must stay well typed:\n%s", dumpResults(report))
			}
			for _, r := range report.Results {
				if r.Time.Growth == analysis.GrowthLogarithmic {
					t.Errorf("%s shape was classified:\n%s", tc.name, dumpResults(report))
				}
			}
		})
	}
}

func TestLowerBoundRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"an inclusive guard", []nestedFixtureOption{replace("for lo < hi {", "for lo <= hi {")}},
		{"a reversed guard", []nestedFixtureOption{replace("for lo < hi {", "for hi < lo {")}},
		{"a guard over another object", []nestedFixtureOption{replace("for lo < hi {", "for lo < key {")}},
		{"a loop initialiser", []nestedFixtureOption{replace("for lo < hi {", "for _ = key; lo < hi; {")}},
		{"a loop post statement", []nestedFixtureOption{replace("for lo < hi {", "for ; lo < hi; lo++ {")}},
		{"the overflow-prone midpoint", []nestedFixtureOption{
			replace("(hi-lo)/2", "(lo+hi)/2"),
		}},
		{"a midpoint off the low endpoint", []nestedFixtureOption{
			replace("m := lo +", "m := hi +"),
		}},
		{"another divisor", []nestedFixtureOption{replace("(hi-lo)/2", "(hi-lo)/3")}},
		{"an extra operation in the midpoint", []nestedFixtureOption{
			replace("m := lo + (hi-lo)/2", "m := lo + (hi-lo)/2 + 0"),
		}},
		{"a statement before the midpoint", []nestedFixtureOption{
			replace("m := lo +", "_ = key\n\t\tm := lo +"),
		}},
		// The at-most comparison is the upper bound's, proved by
		// TestUpperBoundTime; a still-unsupported operator keeps this slot.
		{"another comparison operator", []nestedFixtureOption{replace("xs[m] < key", "xs[m] >= key")}},
		{"a reversed comparison", []nestedFixtureOption{replace("xs[m] < key", "key > xs[m]")}},
		{"an element of another index", []nestedFixtureOption{replace("xs[m] < key", "xs[lo] < key")}},
		{"another target", []nestedFixtureOption{replace("xs[m] < key", "xs[m] < hi")}},
		{"an if with an initialiser", []nestedFixtureOption{
			replace("if xs[m] < key {", "if _ = 0; xs[m] < key {"),
		}},
		{"a missing else", []nestedFixtureOption{replace("\t\t} else {\n\t\t\thi = m\n\t\t}", "\t\t}")}},
		{"a second update in the first branch", []nestedFixtureOption{
			replace("lo = m + 1", "lo = m + 1\n\t\t\tkey++"),
		}},
		{"another stride", []nestedFixtureOption{replace("lo = m + 1", "lo = m + 2")}},
		{"a move without arithmetic", []nestedFixtureOption{replace("lo = m + 1", "lo = m")}},
		{"a branch moving the other endpoint", []nestedFixtureOption{replace("hi = m", "lo = m")}},
		{"a nonshrinking else", []nestedFixtureOption{replace("hi = m", "hi = hi")}},
		{"an else that adds", []nestedFixtureOption{replace("hi = m", "hi = m + 1")}},
		{"a second statement in the else", []nestedFixtureOption{
			replace("hi = m", "hi = m\n\t\t\tkey++"),
		}},
		{"a call instead of a comparison", []nestedFixtureOption{
			replace("if xs[m] < key {", "if helper(xs, m) {"),
			replace("package demo", "package demo\n\nfunc helper(xs []int, m int) bool { return m < len(xs) }\n"),
		}},
		{"an unparenthesized difference", []nestedFixtureOption{
			replace("(hi-lo)/2", "hi-lo/2"),
		}},
		{"a cap instead of len", []nestedFixtureOption{replace("len(xs)", "cap(xs)")}},
		{"a length of another slice", []nestedFixtureOption{
			replace("package demo", "package demo\n\nvar other []int\n"),
			replace("len(xs)", "len(other)"),
		}},
		{"another opening literal", []nestedFixtureOption{replace("lo, hi := 0,", "lo, hi := 1,")}},
		{"the endpoints in two statements", []nestedFixtureOption{
			replace("lo, hi := 0, len(xs)", "lo := 0\n\thi := len(xs)"),
		}},
		{"a statement after the loop", []nestedFixtureOption{
			replace("\treturn lo\n}", "\t_ = hi\n\treturn lo\n}"),
		}},
		{"a trailing statement after the return", []nestedFixtureOption{
			replace("\treturn lo\n}", "\treturn lo\n\treturn lo\n}"),
		}},
		{"another closing return", []nestedFixtureOption{replace("\treturn lo\n}", "\treturn hi\n}")}},
		{"a named result", []nestedFixtureOption{replace(") int {", ") (pos int) {")}},
		{"a third parameter", []nestedFixtureOption{replace("key int) int", "key int, extra int) int")}},
		{"a named slice type", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype ints []int\n"),
			replace("xs []int", "xs ints"),
		}},
		{"a method", []nestedFixtureOption{
			replace("package demo", "package demo\n\ntype demo struct{}\n"),
			replace("func Position(", "func (box demo) Position("),
		}},
		{"a generic declaration", []nestedFixtureOption{replace("func Position(", "func Position[T any](")}},
		{"the search in a closure", []nestedFixtureOption{
			replace("func Position(xs []int, key int) int {", "var position = func(xs []int, key int) int {"),
			replace("\treturn lo\n}", "\treturn lo\n}\n\nvar _ = position\n"),
		}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below the loop denotes the local and not the parameter. The
		// binding checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("m := lo + (hi-lo)/2", "key := lo + (hi-lo)/2"),
			replace("xs[m] < key", "xs[key] < key"),
			replace("lo = m + 1", "lo = key + 1"),
			replace("hi = m", "hi = key"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRefusesSource(t, lowerBoundFixture(testCase.options...))
		})
	}
}

func TestLowerBoundRefusesIllTypedEvidence(t *testing.T) {
	src := lowerBoundFixture(replace("key int", "xs int"))
	report, _ := analyzeSource(t, src)
	if !report.IllTyped {
		t.Fatalf("the fixture was expected not to type check:\n%v", report.TypeErrors)
	}
	for _, result := range report.Results {
		if result.Time.Growth == analysis.GrowthLogarithmic {
			t.Errorf("the ill typed declaration states a logarithmic bound:\n%s", dumpResults(report))
		}
	}
}

// upperBoundFixture is the canonical upper-bound search: the lower-bound
// fixture with its comparison turned to at-most.
func upperBoundFixture(options ...nestedFixtureOption) string {
	src := lowerBoundFixture(replace("xs[m] < key", "xs[m] <= key"))
	for _, option := range options {
		src = option(src)
	}
	return src
}

// TestUpperBoundTime proves the upper-bound search: the half-open family
// accepts the at-most comparison beside the strict one, and the declaration
// and the loop carry the same conditional logarithmic bound.
func TestUpperBoundTime(t *testing.T) {
	const collision = `package demo
func Position(n []int, m int) int {
	N, M := 0, len(n)
	for N < M {
		k := N + (M-N)/2
		if n[k] <= m { N = k + 1 } else { M = k }
	}
	return N
}
`
	for _, tc := range []struct{ src, parameter, symbol string }{
		{upperBoundFixture(), "xs", "n"},
		{collision, "n", "L"},
	} {
		t.Run(tc.symbol+"/"+tc.parameter, func(t *testing.T) {
			checkIntervalSearch(t, tc.src, tc.parameter, tc.symbol, "empty slice", "floor(w/2)", "floor((w-1)/2)", "equal keys")
		})
	}
}

// TestIntervalSearchesAcceptTheMirroredGuard covers the strict interval guard
// written the other way around in the lower bound, the upper bound and the
// peak search.
//
// Reasoning: the guard proves the interval nonempty over the same two endpoint
// locals, so hi > lo states the same fact as lo < hi with the operands and the
// operator mirrored. Each search must therefore report the same conditional
// logarithmic bound for the declaration and the loop. The controls keep the
// acceptance tight: a wrong direction, an inclusive operator and a foreign
// object each stay refused, and every control stays well typed.
func TestIntervalSearchesAcceptTheMirroredGuard(t *testing.T) {
	mirror := replace("for lo < hi {", "for hi > lo {")
	t.Run("the lower bound", func(t *testing.T) {
		checkIntervalSearch(t, lowerBoundFixture(mirror), "xs", "n",
			"empty slice", "floor(w/2)", "floor((w-1)/2)", "equal keys")
	})
	t.Run("the upper bound", func(t *testing.T) {
		checkIntervalSearch(t, upperBoundFixture(mirror), "xs", "n",
			"empty slice", "floor(w/2)", "floor((w-1)/2)", "equal keys")
	})
	t.Run("the peak", func(t *testing.T) {
		checkIntervalSearch(t, strings.Replace(peakSource, "for left < right", "for right > left", 1),
			"samples", "n", "floor(w/2)", "ceil(w/2)", "constant work", "without indexing")
	})
	controls := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"a reversed strict guard", []nestedFixtureOption{replace("for lo < hi {", "for lo > hi {")}},
		{"an inclusive mirrored guard", []nestedFixtureOption{replace("for lo < hi {", "for hi >= lo {")}},
		{"a mirrored guard over a foreign bound", []nestedFixtureOption{replace("for lo < hi {", "for hi > key {")}},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			checkRefusesSource(t, lowerBoundFixture(control.options...))
		})
	}
	t.Run("the peak guard over a foreign object", func(t *testing.T) {
		src := strings.Replace(peakSource, "for left < right", "for right > bound", 1)
		src = strings.Replace(src, "package demo", "package demo\n\nvar bound int", 1)
		checkRefusesSource(t, src)
	})
}

// TestUpperBoundRefusesNeighbouringShapes keeps the near-misses the at-most
// acceptance could have admitted. The shared guards keep their coverage in the
// lower-bound refusals, which check the same objects under the strict test.
func TestUpperBoundRefusesNeighbouringShapes(t *testing.T) {
	testCases := []struct {
		name    string
		options []nestedFixtureOption
	}{
		{"a reversed comparison", []nestedFixtureOption{replace("xs[m] <= key", "key <= xs[m]")}},
		{"an element of another index", []nestedFixtureOption{replace("xs[m] <= key", "xs[lo] <= key")}},
		{"another target", []nestedFixtureOption{replace("xs[m] <= key", "xs[m] <= hi")}},
		{"a nonshrinking lower update", []nestedFixtureOption{replace("lo = m + 1", "lo = lo")}},
		{"a nonshrinking else", []nestedFixtureOption{replace("hi = m", "hi = hi")}},
		{"the overflow-prone midpoint", []nestedFixtureOption{replace("(hi-lo)/2", "(lo+hi)/2")}},
		{"another closing return", []nestedFixtureOption{replace("\treturn lo\n}", "\treturn hi\n}")}},
		// The midpoint shadows the target parameter by the same name, so every
		// reference below the loop denotes the local and not the parameter. The
		// binding checks compare objects, not names, and refuse the shape.
		{"a midpoint that shadows the target", []nestedFixtureOption{
			replace("m := lo + (hi-lo)/2", "key := lo + (hi-lo)/2"),
			replace("xs[m] <= key", "xs[key] <= key"),
			replace("lo = m + 1", "lo = key + 1"),
			replace("hi = m", "hi = key"),
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			checkRefusesSource(t, upperBoundFixture(testCase.options...))
		})
	}
}
