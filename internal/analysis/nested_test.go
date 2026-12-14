package analysis_test

import (
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/analysis"
)

// nestedFixtureOption is one substitution a case makes to the canonical fixture.
type nestedFixtureOption func(src string) string

// nestedFixture is the canonical pair of nested ranges over two independent slice
// parameters, with each case's substitutions applied in order.
//
// Options replace source text rather than fill template slots, so a case states the one
// thing that differs and keeps everything else readable in the fixture.
func nestedFixture(options ...nestedFixtureOption) string {
	src := `package demo

func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`
	for _, option := range options {
		src = option(src)
	}
	return src
}

// replace returns an option that swaps the first piece of source text for another.
func replace(old, new string) nestedFixtureOption {
	return func(src string) string { return strings.Replace(src, old, new, 1) }
}

// before returns an option that prepends one line of source text to a line already there.
func before(anchor, added string) nestedFixtureOption {
	return replace(anchor, added+"\n\t"+anchor)
}

// TestNestedRangesAreEstablishedForOnePair covers the positive half: a pair of nested
// ranges over two independent slice parameters states its two sizes on the outer
// statement.
//
// Reasoning: the pair has two dimensions and no third quantity, so the record carries the
// outer size, the inner size, the inner loop's own line, and the evidence, and a consumer
// reads the three frequencies out of the two sizes. Every case varies one thing at a time,
// and every case owes the same absences: the inner loop carries no nested record of its
// own, the outer loop states no body count, and no cumulative record appears anywhere.
//
// The proof these fixtures also carry is TestNestedRangeTimeIsProved.
func TestNestedRangesAreEstablishedForOnePair(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"

	const body = "total += x + y"

	cases := map[string]struct {
		options    []nestedFixtureOption
		outer      string
		inner      string
		dimensions dimensions
	}{
		"the canonical pair": {
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"a pair whose parameters own the default symbols": {
			options: []nestedFixtureOption{
				replace("xs, ys []int", "n, m []int"),
				replace("xs", "n"),
				replace("ys", "m"),
			},
			outer:      "for _, x := range n {",
			inner:      "for _, y := range m {",
			dimensions: dimensions{"n", "m", "p", "q"},
		},
		"one parameter owns a default symbol": {
			options:    []nestedFixtureOption{replace("ys []int", "m []int"), replace("ys", "m")},
			outer:      canonical,
			inner:      "for _, y := range m {",
			dimensions: dimensions{"xs", "m", "n", "p"},
		},
		"unsigned element types of a named type": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\ntype count uint16\n\nvar zero = count(0)\n"),
				replace("total := 0", "var total count\n\t_ = zero"),
				replace("xs, ys []int", "xs, ys []count"),
				replace(") int {", ") count {"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"a method with a pointer receiver": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\ntype pairer struct{}\n"),
				replace("func Pairs(", "func (p *pairer) Pairs("),
				replace("total := 0", "total := 0\n\t_ = p"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"an accumulating assignment beside an increment": {
			options: []nestedFixtureOption{
				replace(body, "seen += x + y\n\t\t\ttotal++"),
				replace("total := 0", "total := 0\n\tseen := 0"),
			},
			outer:      canonical,
			inner:      inner,
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
		"headers that name no iteration variable": {
			options: []nestedFixtureOption{
				replace(canonical, "for range xs {"),
				replace(inner, "for range ys {"),
				replace(body, "total++"),
			},
			outer:      "for range xs {",
			inner:      "for range ys {",
			dimensions: dimensions{"xs", "ys", "n", "m"},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer := resultAt(t, report, src, testCase.outer)
			fact := outer.NestedRanges
			if fact == nil {
				t.Fatal("the outer range states no nested counts")
			}
			if outer.Trips != nil {
				t.Errorf("the outer range states its own body count beside the pair: %s", describeBound(outer))
			}
			if fact.Outer != testCase.dimensions.of(true) {
				t.Errorf("outer dimension = %+v, want %+v", fact.Outer, testCase.dimensions.of(true))
			}
			if fact.Inner != testCase.dimensions.of(false) {
				t.Errorf("inner dimension = %+v, want %+v", fact.Inner, testCase.dimensions.of(false))
			}
			if fact.Certainty != analysis.CertaintyEstablished {
				t.Errorf("certainty = %v, want established", fact.Certainty)
			}
			if fact.Scope == "" {
				t.Error("the record states no scope")
			}
			innerLine, _ := positionOf(t, src, testCase.inner)
			if fact.InnerLine != innerLine {
				t.Errorf("inner line = %d, want %d", fact.InnerLine, innerLine)
			}
			if len(fact.Evidence) == 0 {
				t.Fatal("the record carries no evidence")
			}
			for _, entry := range fact.Evidence {
				if strings.TrimSpace(entry) == "" {
					t.Errorf("an evidence entry is blank in %v", fact.Evidence)
				}
			}
			// The two dimensions are independent, so neither is stated in the other's
			// symbol and the record names no product.
			if fact.Outer.Symbol == fact.Inner.Symbol {
				t.Errorf("both dimensions are stated in %q", fact.Outer.Symbol)
			}
			checkNothingElseStatesCounts(t, report, outer.Target.Range.Start.Line)
		})
	}
}

// TestNestedRangesAreRefusedForOtherShapes covers the negative half: every shape the
// rules do not establish the pair for states nothing.
//
// Reasoning: every fixture but the last is valid Go, so a refusal there is about the
// shape and not about a type problem the checker would have caught anyway. Each fixture
// is the canonical pair with one thing replaced, so the refusal is that one thing's. The
// refusals are the ones a frequency would be wrong for: one parameter ranged twice, a
// ranged expression that is not a parameter of the declaration, storage the body may
// write, a body that could end early or perform work the rules do not cover, a third
// loop, and a declaration whose evidence is incomplete.
func TestNestedRangesAreRefusedForOtherShapes(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options []nestedFixtureOption
		outer   string
	}{
		"one parameter ranged by both loops": {
			options: []nestedFixtureOption{replace(inner, "for _, y := range xs {")},
		},
		"the inner slice is a local": {
			options: []nestedFixtureOption{before("total := 0", "local := ys")},
		},
		"the inner slice is a field": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\ntype rows struct{ values []int }\n"),
				replace(inner, "for _, y := range r.values {"),
			},
		},
		"the inner slice is a package-level variable": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\nvar shared = []int{1}\n"),
				replace(inner, "for _, y := range shared {"),
			},
		},
		"the outer elements are not fixed-width scalars": {
			options: []nestedFixtureOption{
				replace("xs, ys []int", "xs []any, ys []int"),
				replace(body, "total += y"),
			},
		},
		"the outer ranges over an array": {
			options: []nestedFixtureOption{replace("xs, ys []int", "xs [4]int, ys []int")},
		},
		"the outer header assigns to existing storage": {
			options: []nestedFixtureOption{
				before("total := 0", "var x int"),
				replace(canonical, "for x = range xs {"),
			},
			outer: "for x = range xs {",
		},
		"the outer iteration variable shadows the inner parameter": {
			options: []nestedFixtureOption{replace(canonical, "for _, ys := range xs {")},
			outer:   "for _, ys := range xs {",
		},
		"the outer body holds a second statement": {
			options: []nestedFixtureOption{
				replace("\t\t}\n\t}\n\treturn total", "\t\t}\n\t\ttotal++\n\t}\n\treturn total"),
			},
		},
		"a third loop is nested inside": {
			options: []nestedFixtureOption{
				replace(body, "for _, z := range xs {\n\t\t\t\ttotal += x + y + z\n\t\t\t}"),
			},
		},
		"the inner body ends early": {
			options: []nestedFixtureOption{
				replace(body, body+"\n\t\t\tif y == 0 {\n\t\t\t\treturn total\n\t\t\t}"),
			},
		},
		"the inner body calls a function": {
			options: []nestedFixtureOption{
				replace(body, "total += helper(x + y)"),
				replace("\treturn total\n}", "\treturn total\n}\n\nfunc helper(x int) int { return x }"),
			},
		},
		"the inner body divides": {
			options: []nestedFixtureOption{replace(body, "total += x / y")},
		},
		"the inner body indexes": {
			options: []nestedFixtureOption{replace(body, "total += x + xs[0] + y")},
		},
		"the inner body rebinds the outer slice": {
			options: []nestedFixtureOption{before(body, "xs = nil")},
		},
		"the inner body rebinds the inner slice": {
			options: []nestedFixtureOption{before(body, "ys = nil")},
		},
		"the inner body stores into the inner iteration variable": {
			options: []nestedFixtureOption{before(body, "y = x")},
		},
		"the inner body stores into the outer iteration variable": {
			options: []nestedFixtureOption{before(body, "x = y")},
		},
		"the outer loop is labeled": {
			options: []nestedFixtureOption{replace(canonical, "pairs:\n\t"+canonical)},
		},
		"the pair is inside a function literal": {
			options: []nestedFixtureOption{
				replace("\tfor _, x := range xs {", "walk := func() {\n\t\t"+canonical),
				replace("\treturn total\n}", "\t}\n\twalk()\n\treturn total\n}"),
			},
		},
		"the declaration is generic": {
			options: []nestedFixtureOption{
				replace("func Pairs(xs, ys []int) int {",
					"func Pairs[T int | float64, U int | float64](xs []T, ys []U) int {"),
				replace(body, "total++"),
			},
		},
		"the declaration has a type problem": {
			options: []nestedFixtureOption{before("total := 0", "unused := total")},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			if testCase.options == nil {
				t.Error("a refusal case states no substitution, so it is the accepted pair")
			}
			anchor := testCase.outer
			if anchor == "" {
				anchor = canonical
			}
			if fact := resultAt(t, report, src, anchor).NestedRanges; fact != nil {
				t.Errorf("the refused pair states %+v", *fact)
			}
			for _, result := range report.Results {
				if result.NestedRanges != nil {
					t.Errorf("a result of another shape states %+v", *result.NestedRanges)
				}
			}
		})
	}
}

// TestNestedRangeTimeIsProved covers the inclusive time of the pair, on the outer
// statement and on the declaration that holds it.
//
// Reasoning: the two lengths are independent, so the bound is written over both and is
// never an n² and never the body count alone. Each case states the bound both targets
// report and the two symbols it is stated in, and each case checks that the inner range
// states no nested bound of its own. The refusals are of the lift alone, so each also
// shows the pair keeping its local bound.
func TestNestedRangeTimeIsProved(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options      []nestedFixtureOption
		outer, inner string
		symbols      string
		lifts        bool
	}{
		"the canonical pair": {
			outer: canonical, inner: inner, symbols: "n·(m + 1)", lifts: true,
		},
		// The headers name no variable, because a declared one the body never reads is
		// not valid Go. The empty body still pays range control on all m iterations, so
		// the bound keeps the + 1; it is m = 0 that leaves Θ(1) for one entry.
		"an empty inner body": {
			options: []nestedFixtureOption{
				replace(canonical, "for range xs {"),
				replace(inner, "for range ys {"),
				replace("\t\t\t"+body+"\n", ""),
			},
			outer: "for range xs {", inner: "for range ys {", symbols: "n·(m + 1)", lifts: true,
		},
		"a statement before the outer loop": {
			options: []nestedFixtureOption{
				replace("\tfor _, x := range xs {", "\ttotal++\n\t"+canonical),
			},
			outer: canonical, inner: inner, symbols: "n·(m + 1)", lifts: true,
		},
		"a closing return of a literal": {
			options: []nestedFixtureOption{replace("\treturn total", "\treturn 1")},
			outer:   canonical, inner: inner, symbols: "n·(m + 1)", lifts: true,
		},
		"a declaration the lift refuses": {
			options: []nestedFixtureOption{
				replace("\treturn total", "\treturn 1 % total"),
			},
			outer: canonical, inner: inner, symbols: "n·(m + 1)",
		},
		"the outer slice is rebound before the loop": {
			options: []nestedFixtureOption{before(canonical, "xs = nil")},
			outer:   canonical, inner: inner, symbols: "n·(m + 1)",
		},
		"the inner slice is rebound before the loop": {
			options: []nestedFixtureOption{before(canonical, "ys = nil")},
			outer:   canonical, inner: inner, symbols: "n·(m + 1)",
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer := resultAt(t, report, src, testCase.outer)
			if outer.Time.Growth != analysis.GrowthNestedRanges {
				t.Fatalf("the outer range reports growth %d: %s", outer.Time.Growth, describeBound(outer))
			}
			if want := "1 + " + testCase.symbols; outer.Time.Expression != want {
				t.Errorf("expression = %q, want %q", outer.Time.Expression, want)
			}
			if outer.Time.Dimension.Symbol != "n" || outer.Time.InnerDimension.Symbol != "m" {
				t.Errorf("dimensions = %q and %q, want n and m",
					outer.Time.Dimension.Symbol, outer.Time.InnerDimension.Symbol)
			}
			if outer.Time.Certainty != analysis.CertaintyEstablished || len(outer.Time.Evidence) == 0 {
				t.Errorf("the bound is not established with real evidence: %+v", outer.Time)
			}
			if inner := resultAt(t, report, src, testCase.inner); inner.Time.Growth == analysis.GrowthNestedRanges {
				t.Errorf("the inner range carries the pair's bound: %s", describeBound(inner))
			}
			declaration := onlyFunction(t, report)
			if testCase.lifts {
				if declaration.Time.Growth != analysis.GrowthNestedRanges {
					t.Fatalf("the declaration does not lift the bound: %s", describeBound(*declaration))
				}
				if declaration.Time.InnerDimension != outer.Time.InnerDimension {
					t.Errorf("the declaration states %+v inside, want %+v",
						declaration.Time.InnerDimension, outer.Time.InnerDimension)
				}
				return
			}
			if declaration.Supported() {
				t.Errorf("the refused lift reports a bound: %s", describeBound(*declaration))
			}
			if !outer.Supported() {
				t.Error("the pair lost its own local bound with the lift")
			}
		})
	}
}

// TestNestedRangeTimeRefusals covers what keeps a pair's inclusive time unproved even
// where its two lengths are established.
//
// Reasoning: the growth follows from an established Θ(1) per inner body execution, so
// each fixture adds exactly one thing that leaves one of those executions uncosted or
// conditional. A call, a division, an index, and a branch each either perform work the
// rules classify no bound for or run a statement conditionally, and a conditional bound
// is an assumption rather than evidence. A body that cannot complete is refused by the
// shape rule already, so it states no pair at all and is covered there.
func TestNestedRangeTimeRefusals(t *testing.T) {
	const canonical = "for _, x := range xs {"
	const inner = "for _, y := range ys {"
	const body = "total += x + y"

	cases := map[string]struct {
		options []nestedFixtureOption
		outer   string
	}{
		"the inner body calls a function": {
			options: []nestedFixtureOption{
				replace(body, "total += helper(x + y)"),
				replace("\treturn total\n}", "\treturn total\n}\n\nfunc helper(x int) int { return x }"),
			},
		},
		"the inner body reads a package-level variable": {
			options: []nestedFixtureOption{
				replace("package demo\n", "package demo\n\nvar scale = 2\n"),
				replace(body, "total += x*scale + y"),
			},
		},
		"the inner body divides": {
			options: []nestedFixtureOption{replace(body, "total += x / y")},
		},
		"the inner body indexes": {
			options: []nestedFixtureOption{replace(body, "total += xs[0] + y")},
		},
	}
	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			src := nestedFixture(testCase.options...)
			report, _ := analyzeSource(t, src)
			outer := resultAt(t, report, src, canonical)
			if outer.Time.Growth == analysis.GrowthNestedRanges {
				t.Errorf("the outer range proves a bound it cannot: %s", describeBound(outer))
			}
			if outer.Supported() {
				t.Errorf("the outer range reports a bound: %s", describeBound(outer))
			}
			if inner := resultAt(t, report, src, inner); inner.Supported() {
				t.Errorf("the inner range reports a bound: %s", describeBound(inner))
			}
			declaration := resultAt(t, report, src, "func Pairs(")
			if declaration.Supported() {
				t.Errorf("the declaration reports a bound: %s", describeBound(declaration))
			}
		})
	}
}

// TestNestedRangesSurviveALineDirective covers the physical position the inner loop is
// named by.
//
// Reasoning: a //line directive tells the compiler the following code lives elsewhere, and
// every position this analyzer reports is the unadjusted one. The inner line is a
// statement about where the loop physically is, so it names the physical line and not the
// logical one the directive asks for.
func TestNestedRangesSurviveALineDirective(t *testing.T) {
	const src = `package demo

//line ghost.go:500:2
func Pairs(xs, ys []int) int {
	total := 0
	for _, x := range xs {
		for _, y := range ys {
			total += x + y
		}
	}
	return total
}
`
	report, _ := analyzeSource(t, src)
	fact := resultAt(t, report, src, "for _, x := range xs {").NestedRanges
	if fact == nil {
		t.Fatal("the pair states no nested counts")
	}
	if fact.InnerLine != 7 {
		t.Errorf("inner line = %d, want the physical line 7", fact.InnerLine)
	}
	if strings.Contains(fact.Evidence[0], "500") {
		t.Errorf("an evidence entry carries the logical line: %q", fact.Evidence[0])
	}
}

// resultAt returns the result whose target begins where the anchor begins, which is how
// an expectation names the construct it is about without a hard-coded position.
func resultAt(t *testing.T, report analysis.Report, src, anchor string) analysis.Result {
	t.Helper()
	line, column := positionOf(t, src, anchor)
	for _, result := range report.Results {
		if result.Target.Range.Start.Line == line && result.Target.Range.Start.Column == column {
			return result
		}
	}
	t.Fatalf("no result begins at the anchor %q", anchor)
	return analysis.Result{}
}

// checkNothingElseStatesCounts asserts the absences every positive case owes: the counts
// belong to the outer statement alone, the inner loop states no count of its own, no
// cumulative record appears anywhere in the file, and the outer loop states no body count
// of its own.
func checkNothingElseStatesCounts(t *testing.T, report analysis.Report, outerLine int) {
	t.Helper()
	for _, result := range report.Results {
		if result.NestedRanges != nil && result.Target.Range.Start.Line != outerLine {
			t.Errorf("a second result states nested counts at line %d", result.Target.Range.Start.Line)
		}
		if result.Trips != nil || result.Halving != nil || result.Cumulative != nil {
			t.Errorf("a result states another kind of count at line %d", result.Target.Range.Start.Line)
		}
	}
}

// dimensions states the two sizes and the two symbols one positive case expects.
type dimensions struct {
	outerName string
	innerName string
	outerSym  string
	innerSym  string
}

// of returns the dimension of one half of the pair.
func (d dimensions) of(outer bool) analysis.Dimension {
	name, symbol := d.outerName, d.outerSym
	if !outer {
		name, symbol = d.innerName, d.innerSym
	}
	return analysis.Dimension{
		Name:       name,
		Symbol:     symbol,
		Definition: symbol + " = len(" + name + ")",
	}
}
